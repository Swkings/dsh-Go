package host

import (
	"context"
	"errors"
	"maps"
	"sync"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

type agentTunnel struct {
	client  *dsh.Client
	ctx     context.Context
	cancel  context.CancelFunc
	watches sync.Map // key -> *agentObserver
	node    string
}

type agentObserver struct {
	cancel context.CancelFunc
}

// The DSH connection is shared with chat. Closing this channel only detaches
// its own observers and never cancels a task running on the host.
func TunnelAgents(client *dsh.Client, emit func(map[string]any)) *Channel {
	ctx, cancel := context.WithCancel(context.Background())
	return &Channel{tunnel: &agentTunnel{client: client, ctx: ctx, cancel: cancel}, emit: emit, done: make(chan struct{})}
}

func (t *agentTunnel) call(ctx context.Context, op string, args fields) (fields, error) {
	request := fields{}
	maps.Copy(request, args)
	request["op"] = op
	value, err := t.client.Call(ctx, "agentBackends/call", fields{"request": request})
	reply, _ := value.(fields)
	if err != nil || reply == nil {
		switch op {
		case "submit":
			return nil, errors.New("submission-unknown")
		case "cancel":
			return nil, errors.New("cancel-result-unknown")
		case "instruction-file-save":
			return nil, errors.New("instruction-save-unknown")
		}
		if err != nil {
			return nil, err
		}
		return nil, errors.New("agent-invalid-response")
	}
	if reply["ok"] != true {
		return nil, hostFailure(reply, "agent-failed")
	}
	result, _ := reply["result"].(fields)
	return result, nil
}

func (ch *Channel) tunnelRequest(ctx context.Context, op string, args fields) (fields, error) {
	t := ch.tunnel
	key, _ := args["key"].(string)
	switch op {
	case "link":
		t.node, _ = args["node"].(string)
		return ch.observe(ctx, "", fields{"node": t.node, "hiveOnly": true})
	case "detach", "close":
		if key != "" {
			if old, ok := t.watches.LoadAndDelete(key); ok {
				old.(*agentObserver).cancel()
			}
		}
		if op == "detach" {
			return fields{}, nil
		}
	case "attach":
		return ch.attach(ctx, key)
	}
	result, err := t.call(ctx, op, args)
	if err == nil && op == "open" {
		key, _ = result["key"].(string)
		return ch.attach(ctx, key)
	}
	return result, err
}

func (ch *Channel) attach(ctx context.Context, key string) (fields, error) {
	if key == "" {
		return nil, errors.New("bad-request")
	}
	return ch.observe(ctx, key, fields{"key": key})
}

// The first watch item is the retained snapshot, including any deltas
// between open and attach. Only subsequent messages are pushed to the UI.
func (ch *Channel) observe(ctx context.Context, key string, request fields) (fields, error) {
	t := ch.tunnel
	life, cancel := context.WithCancel(t.ctx)
	w := &agentObserver{cancel}
	if old, ok := t.watches.Swap(key, w); ok {
		old.(*agentObserver).cancel()
	}
	type snapshot struct {
		frame fields
		err   error
	}
	ready := make(chan snapshot, 1)
	go func() {
		defer cancel()
		first, terminal := true, false
		err := t.client.Subscribe(life, "agentBackends/watch", fields{"request": request}, func(item any) {
			if current, _ := t.watches.Load(key); current != w || life.Err() != nil {
				return
			}
			frame, _ := item.(fields)
			if first {
				if key == "" && frame["v"] != float64(1) || key != "" && frame["op"] != "attached" {
					ready <- snapshot{err: errors.New("agent-invalid-snapshot")}
					cancel()
					return
				}
				first = false
				ready <- snapshot{frame: frame}
				return
			}
			if key == "" {
				frames, _ := frame["frames"].([]any)
				for _, row := range frames {
					data, _ := row.([]any)
					if err := ch.hiveData(data); err != nil {
						ch.Close()
						ch.emit(fields{"op": "disconnected"})
						return
					}
				}
			} else if frame["op"] == "events" || frame["op"] == "closed" {
				frame["key"] = key
				ch.emit(frame)
				if frame["op"] == "closed" {
					terminal = true
					cancel()
				}
			}
		})
		if !t.watches.CompareAndDelete(key, w) || life.Err() != nil || terminal {
			return
		}
		if first {
			if err == nil {
				err = errOffline
			}
			ready <- snapshot{err: err}
		} else {
			ch.Close()
			ch.emit(fields{"op": "disconnected"})
		}
	}()
	select {
	case res := <-ready:
		return res.frame, res.err
	case <-ctx.Done():
		cancel()
		return nil, ctx.Err()
	case <-life.Done():
		select {
		case res := <-ready:
			return res.frame, res.err
		default:
			return nil, errOffline
		}
	}
}
