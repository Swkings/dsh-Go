package dsh

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

type alertFixture struct {
	t       *testing.T
	c       *Client
	m       *mux
	alerts  chan ChatAlert
	cancel  context.CancelFunc
	stopped chan error
}

func alertMux() *mux {
	m := &mux{ready: make(chan struct{}), done: make(chan struct{}), err: errDisconnected, streams: map[string]*subscription{}, pending: map[string]pendingRequest{}}
	close(m.ready)
	return m
}

func newAlerts(t *testing.T, rpc profileRPC, paired bool) *alertFixture {
	return startAlerts(t, rpc, paired, (*Client).WatchChatAlerts)
}

func startAlerts(t *testing.T, rpc profileRPC, paired bool, watch func(*Client, context.Context, func(ChatAlert)) error) *alertFixture {
	c := profileClient(t, rpc)
	c.mux = alertMux()
	c.paired = paired
	ctx, cancel := context.WithCancel(t.Context())
	f := &alertFixture{t: t, c: c, m: c.mux, cancel: cancel, stopped: make(chan error, 1), alerts: make(chan ChatAlert, 16)}
	go func() {
		f.stopped <- watch(c, ctx, func(a ChatAlert) { f.alerts <- a })
	}()
	t.Cleanup(func() {
		cancel()
		if !errors.Is(<-f.stopped, context.Canceled) {
			t.Error("watch did not stop")
		}
	})
	synctest.Wait()
	return f
}

func (f *alertFixture) expect(want ...ChatAlert) {
	f.t.Helper()
	synctest.Wait()
	if len(f.alerts) != len(want) {
		f.t.Fatalf("wanted %d alerts, got %d", len(want), len(f.alerts))
	}
	for i, a := range want {
		if <-f.alerts != a {
			f.t.Fatalf("incorrect %s identity or contents at %d", want[i].Kind, i)
		}
	}
}

func (f *alertFixture) edge(event string, args ...any) {
	f.m.hostEvent(f.t.Context(), object{"type": "emit", "event": "api-session/" + event, "args": args})
}

func (f *alertFixture) reconnect() {
	next := alertMux()
	f.c.mu.Lock()
	close(f.m.done)
	f.c.mux = next
	f.c.mu.Unlock()
	f.m = next
	f.expect(ChatAlert{Kind: "reset"})
	time.Sleep(250 * time.Millisecond)
	synctest.Wait()
}

func alertOK(value any) object { return object{"ok": true, "value": value} }

func TestChatAlertsPending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newAlerts(t, func(method string, args object) object {
			if method != "session/list" {
				t.Error("a notification read private request details")
			}
			return alertOK(object{"items": []object{
				{"sessionId": "nested", "origin": "subagent", "parentSessionId": "child", "running": false},
				{"sessionId": "child", "origin": "subagent", "parentSessionId": "root", "running": false},
			}})
		}, false)
		ask := func(id, kind string) ChatAlert {
			event := "approval/request"
			if kind == "question" {
				event = "user-questions/request"
			}
			f.m.hostEvent(t.Context(), object{"type": "waterfall", "agentId": "nested", "eventId": id, "event": event,
				"request": object{"reason": "private", "questions": []any{object{"question": "private", "intent": object{"kind": "plan-review"}}}}})
			return ChatAlert{Kind: kind, SessionID: "nested", RootID: "root", ID: id, Request: f.m.pending[id].EventID}
		}
		retire := func(id string) { f.m.hostEvent(t.Context(), object{"type": "cancel", "eventId": id}) }
		a := ask("one", "approval")
		ask("fast", "question")
		time.Sleep(799 * time.Millisecond)
		f.expect()
		retire("fast")
		if a.Request == "" || a.Request == a.ID || ask("one", "approval") != a {
			t.Fatal("request identity changed")
		}
		b := ask("two", "question")
		time.Sleep(time.Millisecond)
		f.expect(a)
		time.Sleep(799 * time.Millisecond)
		f.expect(b)
		retire("one")
		a.Kind, a.RootID = "gone", ""
		f.expect(a)
		replacement := ask("one", "approval")
		f.m.publish(t.Context(), "one", Event{Type: "resolved", EventID: a.Request})
		time.Sleep(800 * time.Millisecond)
		f.expect(replacement)
		f.reconnect()
		again := ask("two", "question")
		if again.Request == b.Request {
			t.Fatal("reconnected request reused the original action")
		}
		time.Sleep(800 * time.Millisecond)
		f.expect(again)
		f.edge("removed", "nested")
		again.Kind, again.RootID = "gone", ""
		f.expect(again)
		retire("two")
		f.expect()
	})
}

func alertPage(seq int, kind, cause string) object {
	return alertOK(object{"records": []object{{"event": object{"seq": seq, "type": "turn/end", "data": object{
		"reason": object{"kind": kind, "reason": object{"kind": cause}, "message": "private"},
	}}}}})
}

func TestChatAlertsTurns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		seq, kind, cause := 8, "completed", ""
		pages := 0
		f := newAlerts(t, func(method string, args object) object {
			req := obj(args["request"])
			switch method {
			case "session/list":
				return alertOK(object{"items": []object{
					{"sessionId": "s", "running": false, "updatedAt": 5},
					{"sessionId": "child", "origin": "subagent", "running": true},
				}})
			case "session/prompt":
				return alertOK(object{})
			case "session/projections":
				if req["sessionId"] != "s" {
					t.Error("subagent outcome was probed")
				}
				return alertOK(object{"asOfSeq": seq + 1})
			case "session/page":
				pages++
				if req["throughSeq"] != float64(seq+1) || obj(req["address"])["sessionId"] != "s" {
					t.Error("incorrect history cut")
				}
				if req["maxMessages"] == float64(1) {
					return alertOK(object{"records": []object{{"event": object{"seq": seq + 1, "type": "bookkeeping"}}}})
				}
				if req["maxMessages"] != float64(4) {
					t.Error("unexpected page size")
				}
				return alertPage(seq, kind, cause)
			}
			t.Error("unexpected RPC")
			return nil
		}, false)
		f.edge("status", "child", false)
		f.edge("status", "s", false)
		f.expect()
		if pages != 0 {
			t.Fatal("initial idle list triggered a history probe")
		}
		if err := f.c.Prompt(t.Context(), "s", "test", uuid()); err != nil {
			t.Fatal("fixture prompt failed")
		}
		f.edge("status", "s", false)
		f.expect(ChatAlert{Kind: "completed", SessionID: "s", ID: "s@8"})
		if pages != 2 {
			t.Fatal("missing widened page")
		}
		turn := func() {
			f.edge("status", "s", true)
			f.edge("status", "s", false)
		}
		turn()
		f.expect()
		seq, kind, cause = 9, "aborted", "user"
		turn()
		f.expect()
		seq, cause = 10, "hook"
		turn()
		f.expect(ChatAlert{Kind: "stopped", SessionID: "s", ID: "s@10"})
		seq, kind = 11, "max-tokens"
		turn()
		f.expect(ChatAlert{Kind: "completed", SessionID: "s", ID: "s@11"})
		seq, kind = 12, "error"
		turn()
		f.expect(ChatAlert{Kind: "failed", SessionID: "s", ID: "s@12"})
		f.edge("removed", "s")
		f.expect(ChatAlert{Kind: "gone", SessionID: "s", ID: "s@12"})
	})
}
