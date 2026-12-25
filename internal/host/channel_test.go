package host

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func channelPeer(t *testing.T, exchange func(context.Context, *websocket.Conn)) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-only" {
			t.Error("missing socket authentication")
		}
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer ws.CloseNow()
		exchange(r.Context(), ws)
	}))
	t.Cleanup(server.Close)
	return &Client{http: server.Client(), endpoint: server.URL, token: "test-only"}
}

func TestChannelRequiresReady(t *testing.T) {
	c := channelPeer(t, func(ctx context.Context, ws *websocket.Conn) {
		wsjson.Write(ctx, ws, map[string]any{"op": "events", "v": 1})
	})
	if _, err := c.Agents(t.Context(), nil); err == nil || err.Error() != "agent-invalid-ready" {
		t.Fatal("accepted a non-ready first frame")
	}
}

func TestChannelConcurrentCallsAndLostSubmission(t *testing.T) {
	var submissions atomic.Int32
	c := channelPeer(t, func(ctx context.Context, ws *websocket.Conn) {
		wsjson.Write(ctx, ws, map[string]any{"op": "ready", "v": 1})
		var requests [2]map[string]any
		for i := range requests {
			if err := wsjson.Read(ctx, ws, &requests[i]); err != nil {
				t.Error(err)
				return
			}
		}
		for _, cmd := range []map[string]any{requests[1], requests[0]} {
			wsjson.Write(ctx, ws, map[string]any{"id": cmd["id"], "ok": true, "result": map[string]any{"backend": cmd["backend"]}})
		}
		for _, outcome := range []string{"failed", "unknown", "skipped"} {
			var req map[string]any
			if err := wsjson.Read(ctx, ws, &req); err != nil {
				t.Error(err)
				return
			}
			wsjson.Write(ctx, ws, map[string]any{"id": req["id"], "ok": true, "result": map[string]any{"outcome": outcome}})
		}
		var cmd map[string]any
		if wsjson.Read(ctx, ws, &cmd) == nil && cmd["op"] == "submit" {
			submissions.Add(1)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ch, err := c.Agents(ctx, func(map[string]any) {})
	if err != nil {
		t.Fatal(err)
	}
	defer ch.Close()
	var group sync.WaitGroup
	for _, name := range []string{"a", "b"} {
		group.Go(func() {
			result, err := ch.Call(ctx, "sessions", map[string]any{"backend": name, "op": "other"})
			if err != nil || result["backend"] != name {
				t.Error("wrong caller received session catalog", err)
			}
		})
	}
	group.Wait()
	for _, code := range []string{"cancel-failed", "cancel-result-unknown", ""} {
		result, err := ch.Call(ctx, "cancel", map[string]any{"target": map[string]any{"instanceId": "one", "turnToken": 3}})
		if code != "" && (err == nil || err.Error() != code) || code == "" && (err != nil || result["outcome"] != "skipped") {
			t.Fatal("incorrect cancellation outcome", code, err)
		}
	}
	if _, err := ch.Call(ctx, "submit", map[string]any{"key": "k"}); err == nil || err.Error() != "submission-unknown" || submissions.Load() != 1 {
		t.Fatal("missing acknowledgement must not accept or replay input", err)
	}
}
