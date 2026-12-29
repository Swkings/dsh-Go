package host

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type Channel struct {
	ws          *websocket.Conn
	tunnel      *agentTunnel
	emit        func(map[string]any)
	local       bool
	next        atomic.Uint64
	closed      atomic.Bool
	done        chan struct{}
	calls       sync.Map // string request ID -> func(fields)
	attachments sync.Map // attached session key -> *agentAttachment
	hive        hiveLink
}

func (c *Client) Agents(ctx context.Context, emit func(map[string]any)) (*Channel, error) {
	ws, res, err := websocket.Dial(ctx, c.endpoint+"/dsh-go/v1/agent-backends/channel", &websocket.DialOptions{
		HTTPClient: c.http,
		HTTPHeader: c.headers(),
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		c.stale.Store(true)
		if res != nil && res.StatusCode == 401 {
			return nil, errors.New("unauthorized")
		}
		return nil, errOffline
	}
	ws.SetReadLimit(4 << 20)
	var hello struct {
		Op string
		V  int
	}
	if err := wsjson.Read(ctx, ws, &hello); err != nil || hello.Op != "ready" || hello.V != 1 {
		ws.CloseNow()
		return nil, errors.New("agent-invalid-ready")
	}
	ch := &Channel{ws: ws, emit: emit, local: c.file != "", done: make(chan struct{})}
	go ch.read()
	return ch, nil
}

func (ch *Channel) Alive() bool { return !ch.closed.Load() }

func (ch *Channel) Close() {
	if !ch.closed.Swap(true) {
		close(ch.done)
		if ch.tunnel != nil {
			ch.tunnel.cancel()
		} else {
			ch.ws.CloseNow()
		}
	}
}

func (ch *Channel) read() {
	defer func() {
		if ch.Alive() {
			ch.Close()
			ch.emit(map[string]any{"op": "disconnected"})
		}
	}()
	for {
		var msg any
		if err := wsjson.Read(context.Background(), ch.ws, &msg); err != nil {
			return
		}
		switch frame := msg.(type) {
		case map[string]any:
			if id, ok := frame["id"].(string); ok {
				if call, found := ch.calls.LoadAndDelete(id); found {
					call.(func(fields))(frame)
				}
			} else if frame["op"] != nil {
				key, _ := frame["key"].(string)
				switch frame["op"] {
				case "closed":
					ch.attachments.Delete(key)
				case "events":
					if value, ok := ch.attachments.Load(key); ok {
						value.(*agentAttachment).observe(frame)
					}
				}
				ch.emit(frame)
			}
		case []any:
			if err := ch.hiveData(frame); err != nil {
				return
			}
		}
	}
}

// Call never resubmits on disconnect. A submit with a lost reply can be checked
// via "submission" with the original clientMessageId.
func (ch *Channel) Call(ctx context.Context, op string, args map[string]any) (map[string]any, error) {
	switch op {
	case "hive-watch", "hive-room", "hive-stop":
		return ch.watch(ctx, op, args)
	case "handoff", "inventory", "instruction-file", "instruction-file-save":
		return ch.sessionContext(ctx, op, args)
	case "agent-file-stage", "agent-file-submit", "agent-file-cancel":
		return ch.agentFile(ctx, op, args)
	case "subagent-history", "subagent-stop", "task-stop", "task-output":
		return ch.agentTask(ctx, op, args)
	case "cancel":
		if args["target"] == nil {
			return nil, errors.New("missing-turn-target")
		}
	case "auth", "custom-agents", "custom-agent-add", "custom-agent-remove",
		"api-keys", "api-key-save", "api-key-use", "api-key-remove",
		"channels", "channel-save", "channel-remove", "channel-use", "channel-models", "channel-test":
		return ch.configure(ctx, op, args)
	case "list", "settings", "install", "sessions", "preview", "open", "attach", "detach",
		"close", "close-all", "submit", "submission", "permission", "question", "rename",
		"capabilities", "model", "mode", "effort", "context", "compact", "goal", "commands",
		"ask-answer", "room-open", "room-say", "room-add", "room-assign", "room-answer",
		"room-stop", "room-delete", "room-seat-rename", "room-seat-add", "room-seat-remove":
	default:
		return nil, errors.New("unknown-op")
	}
	if op == "detach" || op == "close" {
		key, _ := args["key"].(string)
		ch.attachments.Delete(key)
	}
	result, err := ch.request(ctx, op, args)
	if err == nil && op == "cancel" {
		switch result["outcome"] {
		case "unknown":
			return nil, errors.New("cancel-result-unknown")
		case "failed":
			return nil, errors.New("cancel-failed")
		}
	}
	return result, err
}

func (ch *Channel) request(ctx context.Context, op string, args map[string]any) (map[string]any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !ch.Alive() {
		return nil, errOffline
	}
	if ch.tunnel != nil {
		return ch.tunnelRequest(ctx, op, args)
	}
	id := strconv.FormatUint(ch.next.Add(1), 10)
	cmd := make(map[string]any, len(args)+2)
	maps.Copy(cmd, args)
	cmd["id"], cmd["op"] = id, op
	data, err := json.Marshal(cmd)
	if err != nil {
		return nil, err
	}
	if len(data) > 4<<20 {
		return nil, errors.New("agent-request-too-large")
	}
	reply := make(chan map[string]any, 1)
	ch.calls.Store(id, func(frame fields) {
		// Install before the reader processes any events held behind this snapshot.
		if (op == "attach" || op == "open") && frame["ok"] == true {
			view, _ := frame["result"].(fields)
			ch.attachSession(view)
		}
		reply <- frame
	})
	defer ch.calls.Delete(id)
	if err := ch.ws.Write(ctx, websocket.MessageText, data); err == nil {
		var frame map[string]any
		select {
		case frame = <-reply:
		case <-ctx.Done():
		case <-ch.done:
		}
		// A received acknowledgement wins over a simultaneous close.
		if frame == nil {
			select {
			case frame = <-reply:
			default:
			}
		}
		if frame != nil {
			if frame["ok"] != true {
				return nil, hostFailure(frame, "agent-failed")
			}
			result, _ := frame["result"].(map[string]any)
			return result, nil
		}
	}
	if op == "submit" {
		return nil, errors.New("submission-unknown")
	}
	if op == "cancel" {
		return nil, errors.New("cancel-result-unknown")
	}
	if op == "instruction-file-save" {
		return nil, errors.New("instruction-save-unknown")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, errOffline
}
