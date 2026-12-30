package desktop

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestUsageChatScope(t *testing.T) {
	type row = map[string]any
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	events := make(chan dsh.Event, 16)
	s := New(func(name string, v any) {
		if name == "chat" {
			e := v.(dsh.Event)
			if e.Type == "snapshot" || e.Type == "usage" {
				events <- e
			}
		}
	})
	defer s.ServiceShutdown()
	releaseSeed := make(chan struct{})
	promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/session/projections" {
			var request struct{ RPCID string }
			if json.NewDecoder(r.Body).Decode(&request) != nil {
				t.Error("invalid seed request")
				return
			}
			select {
			case <-releaseSeed:
			case <-ctx.Done():
				return
			}
			seed := row{"asOfSeq": 6, "values": row{
				"tokenUsage":      row{"cacheReadTokens": 55},
				"contextPressure": row{"projectedTokens": 99},
			}}
			json.NewEncoder(w).Encode(row{"type": "server-response", "rpcId": request.RPCID, "result": row{"ok": true, "value": seed}})
			return
		}
		if r.URL.Path != "/api/remote.mux" {
			t.Error("unexpected endpoint")
			return
		}
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer ws.CloseNow()
		send := func(id any, value row) {
			if err := wsjson.Write(ctx, ws, row{"type": "item", "streamId": id, "value": value}); err != nil && ctx.Err() == nil {
				t.Error(err)
			}
		}
		baseline := func(id any, projections row) {
			send(id, row{"type": "baseline", "value": row{"projections": projections}})
		}
		var previous any
		for {
			var frame row
			if wsjson.Read(ctx, ws, &frame) != nil {
				return
			}
			stream := frame["streamId"]
			switch frame["endpoint"] {
			case "$events":
				send(stream, row{"type": "ready", "clientId": "test"})
			case "session/follow":
				send(stream, row{"type": "snapshot", "cursor": 0, "records": []any{}})
			case "session/control":
				late := row{"sessionId": "same", "seq": 99, "key": "sessionStats", "value": row{"turns": 99}}
				if previous == nil {
					previous = stream
					send(stream, late)
					baseline(stream, row{})
					send(stream, row{"sessionId": "other", "seq": 32, "key": "tokenUsage", "value": row{"outputTokens": 2}})
					send(stream, row{"sessionId": "same", "seq": 7, "changes": []any{
						row{"key": "contextPressure", "val": row{"projectedTokens": 0}},
						row{"key": "sessionStats", "val": row{"turns": 1}},
					}})
				} else {
					send(previous, late)
					baseline(stream, row{"same": row{"asOfSeq": 1, "values": row{"sessionStats": row{"turns": 0}}}})
					baseline(stream, row{"same": row{"asOfSeq": 2, "values": row{}}})
				}
			}
		}
	})
	next := func() dsh.Event {
		t.Helper()
		select {
		case e := <-events:
			if e.SessionID != "same" || e.Scope == "" {
				t.Fatal("missing event owner")
			}
			return e
		case <-ctx.Done():
			t.Fatal("waiting for snapshot or usage")
		}
		return dsh.Event{}
	}
	watch := func() string {
		t.Helper()
		if err := s.Watch("same", -1, watchConnection(t, s)); err != nil {
			t.Fatal(err)
		}
		snapshot := next()
		if snapshot.Type != "snapshot" {
			t.Fatal("unexpected usage before snapshot")
		}
		return snapshot.Scope
	}
	expect := func(scope string, want map[string]int64) {
		t.Helper()
		e := next()
		if e.Type != "usage" || e.Scope != scope || !maps.Equal(e.Usage, want) {
			t.Fatalf("stale or incorrect usage: %v", e.Usage)
		}
	}
	first := watch()
	expect(first, nil)
	expect(first, map[string]int64{"projectedTokens": 0, "turns": 1})
	close(releaseSeed)
	expect(first, map[string]int64{"projectedTokens": 0, "turns": 1, "cacheRead": 55})
	second := watch()
	if first == second {
		t.Fatal("reused chat scope")
	}
	expect(second, map[string]int64{"turns": 0})
	expect(second, nil)
}
