package host

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"sync"

	"github.com/coder/websocket/wsjson"
)

// The desktop is a leaf. It only reads the host's public hive and room feeds,
// never a mailbox (whose acknowledgement would discard messages).
type hiveLink struct {
	control sync.Mutex
	host    string
	watch   string
	next    int
	mu      sync.Mutex
	feeds   map[int]*feed
}

type feed struct {
	watch string
	name  string
	epoch string
	after float64
}

func (ch *Channel) watch(ctx context.Context, op string, args map[string]any) (map[string]any, error) {
	h := &ch.hive
	h.control.Lock()
	defer h.control.Unlock()
	tag, _ := args["watch"].(string)
	room, _ := args["room"].(string)
	if tag == "" || strings.Contains(room, "/") {
		return nil, errors.New("bad-request")
	}
	if op == "hive-watch" && h.host == "" {
		var node [6]byte
		rand.Read(node[:])
		info, err := ch.request(ctx, "link", map[string]any{"node": base64.RawURLEncoding.EncodeToString(node[:])})
		if err != nil {
			return nil, err
		}
		h.host, _ = info["node"].(string)
		if h.host == "" {
			return nil, errors.New("hive-invalid-host")
		}
		h.feeds = make(map[int]*feed)
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if op != "hive-watch" && tag != h.watch {
		return nil, errors.New("hive-watch-ended")
	}
	for id, f := range h.feeds {
		if op == "hive-room" && !strings.HasPrefix(f.name, "t/") {
			continue
		}
		delete(h.feeds, id)
		if err := ch.sendFrame(ctx, []any{"close", id}); err != nil {
			return nil, errOffline
		}
	}
	var names []string
	switch op {
	case "hive-stop":
		h.watch = ""
	case "hive-watch":
		h.watch = tag
		names = []string{"hive", "talk"}
	case "hive-room":
		if room != "" {
			names = []string{"t/" + room}
		}
	}
	for _, name := range names {
		h.next++
		h.feeds[h.next] = &feed{watch: tag, name: name}
		if err := ch.sendFrame(ctx, []any{"open", h.next, h.host + "/" + name, struct{}{}}); err != nil {
			return nil, errOffline
		}
	}
	return map[string]any{"node": h.host}, nil
}

func (ch *Channel) hiveData(frame []any) error {
	if len(frame) < 3 || frame[0] != "data" {
		return nil
	}
	id, _ := frame[1].(float64)
	h := &ch.hive
	h.mu.Lock()
	f := h.feeds[int(id)]
	h.mu.Unlock()
	if f == nil {
		return nil
	}
	out := map[string]any{"op": "hive", "watch": f.watch, "name": f.name}
	if frame[2] == nil {
		out["gone"] = true
		ch.emit(out)
		return nil
	}
	if len(frame) > 3 {
		header, _ := frame[3].(map[string]any)
		if epoch, ok := header["epoch"].(string); ok {
			f.epoch = epoch
			f.after, _ = header["floor"].(float64)
			out["reset"] = true
		}
	}
	entries, _ := frame[2].([]any)
	bodies := make([]any, 0, len(entries))
	for _, raw := range entries {
		entry, _ := raw.([]any)
		if len(entry) < 2 {
			return errors.New("hive-invalid-entry")
		}
		at, _ := entry[0].(float64)
		if at > f.after {
			bodies = append(bodies, entry[1])
			f.after = at
		}
	}
	out["entries"] = bodies
	ch.emit(out)
	if len(entries) > 0 {
		return ch.sendFrame(context.Background(), []any{"ack", id, f.epoch, f.after})
	}
	return nil
}

func (ch *Channel) sendFrame(ctx context.Context, frame []any) error {
	if ch.tunnel == nil {
		return wsjson.Write(ctx, ch.ws, frame)
	}
	_, err := ch.tunnel.call(ctx, "frames", map[string]any{"node": ch.tunnel.node, "frames": []any{frame}})
	return err
}
