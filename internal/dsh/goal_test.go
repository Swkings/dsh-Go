package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestGoalReadLegacy(t *testing.T) {
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		rpc, args := readCall(t, r)
		var value any
		switch r.URL.Path {
		case "/api/goals/get":
			if args["agentId"] == "forbidden" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusNotFound)
			return
		case "/api/session/projections":
			values := object{"other": "unrelated"}
			switch obj(args["request"])["sessionId"] {
			case "stored":
				values["goal"] = object{"goal": object{
					"id": "g", "objective": "read", "phase": "active", "revision": 5, "maxGoalRounds": 9,
				}, "roundsStarted": 2}
			case "empty":
				values["goal"] = nil
			case "malformed":
				values["goal"] = object{"goal": object{"phase": "paused"}}
			case "unsupported":
			default:
				t.Error("permission denial must not fall back")
			}
			value = object{"values": values}
		default:
			t.Error("unexpected RPC")
		}
		json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": rpc, "result": object{"ok": true, "value": value}})
	})
	ctx := t.Context()
	goal, err := c.Goal(ctx, "stored")
	if err != nil || goal["id"] != "g" || goal["revision"] != 5.0 || goal["roundsStarted"] != 2.0 ||
		goal["other"] != nil || goal["activation"] != nil {
		t.Fatal("wrong projection", err)
	}
	if empty, err := c.Goal(ctx, "empty"); err != nil || empty != nil {
		t.Fatal("explicitly empty goal must be distinguishable from an unknown one", err)
	}
	if _, err := c.Goal(ctx, "malformed"); !errors.Is(err, errProtocol) {
		t.Fatal("cannot submit against an invalid ref")
	}
	for id, status := range map[string]int{"forbidden": 403, "unsupported": 404} {
		_, err := c.Goal(ctx, id)
		if code, ok := errors.AsType[*HTTPError](err); !ok || code.Status != status {
			t.Error("wrong refusal", id)
		}
	}
}

func TestGoalWatcherDoesNotOwnChat(t *testing.T) {
	ctx := t.Context()
	m := &mux{streams: map[string]*subscription{}, pending: map[string]pendingRequest{}}
	for _, name := range []string{"chat", "goal", "other"} {
		id := "s"
		if name == "other" {
			id = "other"
		}
		m.streams[name] = &subscription{session: id, goal: name != "chat", ctx: ctx, queue: make(chan delivery, 8)}
	}
	m.hostEvent(ctx, object{"type": "waterfall", "event": "approval/request", "eventId": "a", "agentId": "s"})
	m.hostEvent(ctx, object{"type": "emit", "event": "goal/activation-changed", "args": []any{object{"sessionId": "s", "goal": object{"id": "g", "revision": 3, "activation": "armed"}}}})
	m.hostEvent(ctx, object{"type": "emit", "event": "api-session/status", "args": []any{"s", false}})
	m.hostEvent(ctx, object{"type": "emit", "event": "commands/change"})
	m.hostEvent(ctx, object{"type": "cancel", "eventId": "a"})
	for name, expected := range map[string][]string{
		"chat":  {"approval", "status", "commands", "resolved"},
		"goal":  {"goal", "status"},
		"other": {},
	} {
		queue := m.streams[name].queue
		if len(queue) != len(expected) {
			t.Fatalf("%s received %d notifications", name, len(queue))
		}
		for _, kind := range expected {
			if (<-queue).host.Type != kind {
				t.Fatalf("wrong event delivered to %s", name)
			}
		}
	}
}

func TestGoalWatcherReconnect(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	var opened atomic.Int32
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.CloseNow()
		open := func(endpoint string) any {
			var frame object
			if err := wsjson.Read(ctx, conn, &frame); err != nil || frame["endpoint"] != endpoint {
				t.Error("expected " + endpoint)
			}
			return frame["streamId"]
		}
		send := func(id any, value object) {
			if err := wsjson.Write(ctx, conn, object{"type": "item", "streamId": id, "value": value}); err != nil {
				t.Error(err)
			}
		}
		events := open("$events")
		send(events, object{"type": "ready", "clientId": "local"})
		id := open("session/control")
		if opened.Add(1) == 1 {
			send(id, object{"type": "baseline", "value": object{"projections": object{"s": object{"asOfSeq": 12}}}})
			send(id, object{"sessionId": "other", "seq": 25, "key": "goal"})
			send(id, object{"sessionId": "s", "seq": 12, "key": "goal"})
			send(id, object{"sessionId": "s", "seq": 14, "key": "title"})
			send(id, object{"sessionId": "s", "seq": 14, "changes": []object{{"key": "title"}, {"key": "goal", "val": nil}}})
			send(id, object{"sessionId": "s", "seq": 14, "key": "goal"})
			send(events, object{"type": "emit", "event": "goal/activation-changed", "args": []any{object{"sessionId": "s"}}})
			return
		}
		send(id, object{"type": "baseline", "value": object{}})
		send(id, object{"sessionId": "s", "seq": 3, "key": "goal", "value": nil})
		if err := wsjson.Write(ctx, conn, object{"type": "end", "streamId": id}); err != nil {
			t.Error(err)
		}
	})
	count := 0
	if err := c.WatchGoal(ctx, "s", func() { count++ }); err != nil || count != 5 || opened.Load() != 2 {
		t.Fatalf("wrong invalidations or reconnects: %d, %d, %v", count, opened.Load(), err)
	}
}
