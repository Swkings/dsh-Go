package dsh

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestSessionAttention(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		m := &mux{
			streams: map[string]*subscription{}, pending: map[string]pendingRequest{},
			done: make(chan struct{}), err: errDisconnected,
		}
		request := func(wire, id, kind string) {
			frame := object{"type": "waterfall", "eventId": wire, "agentId": id}
			if kind == "approval" {
				frame["event"] = "approval/request"
				frame["request"] = object{"toolName": "private", "callId": "tool", "reason": "private"}
			} else {
				questions := []any{object{"question": "private"}}
				if kind == "plan" {
					questions = append(questions, object{"intent": object{"kind": "plan-review"}})
				}
				frame["event"] = "user-questions/request"
				frame["request"] = object{"questions": questions}
			}
			m.hostEvent(ctx, frame)
		}
		retire := func(wire string) {
			m.hostEvent(ctx, object{"type": "cancel", "eventId": wire})
		}

		// A request can already be waiting when the sidebar opens.
		request("q", "main", "question")
		time.Sleep(800 * time.Millisecond)
		out := make(chan Event, 16)
		done := make(chan error, 1)
		go func() { done <- m.watchSessions(ctx, func(e Event) { out <- e }) }()
		expect := func(want map[string]string) {
			t.Helper()
			synctest.Wait()
			select {
			case got := <-out:
				if !reflect.DeepEqual(got, Event{Type: "attention", Pending: want}) {
					t.Fatal("incorrect snapshot or private fields leaked")
				}
			default:
				t.Fatal("missing attention snapshot")
			}
		}
		quiet := func() {
			t.Helper()
			synctest.Wait()
			if len(out) > 0 {
				t.Fatal("unexpected notification")
			}
		}
		if e := <-out; e.Type != "ready" {
			t.Fatal("missing ready")
		}
		expect(map[string]string{"main": "question"})
		request("p", "main", "plan")
		request("child", "subagent", "question")
		request("a", "main", "approval")
		old := m.pending["a"].EventID
		time.Sleep(799 * time.Millisecond)
		quiet()
		retire("a")
		request("a", "main", "approval")
		time.Sleep(time.Millisecond)
		expect(map[string]string{"main": "plan", "subagent": "question"})
		request("a", "main", "approval") // A duplicate must not restart the timer.
		m.publish(ctx, "a", Event{Type: "resolved", EventID: old})
		time.Sleep(798 * time.Millisecond)
		quiet()
		time.Sleep(time.Millisecond)
		expect(map[string]string{"main": "approval", "subagent": "question"})
		retire("a")
		expect(map[string]string{"main": "plan", "subagent": "question"})
		retire("p")
		expect(map[string]string{"main": "question", "subagent": "question"})
		retire("q")
		expect(map[string]string{"subagent": "question"})
		retire("child")
		expect(nil)

		request("next", "main", "approval")
		time.Sleep(800 * time.Millisecond)
		expect(map[string]string{"main": "approval"})
		m.retireRequests()
		close(m.done)
		expect(nil)
		if !errors.Is(<-done, errDisconnected) {
			t.Fatal("missing disconnect")
		}
		quiet()
	})
}

func TestSessionListIsolation(t *testing.T) {
	ctx := t.Context()
	m := &mux{streams: map[string]*subscription{}, pending: map[string]pendingRequest{}}
	for name, sub := range map[string]*subscription{
		"list": {sessions: true},
		"chat": {session: "root"},
		"goal": {session: "root", goal: true},
		"tool": {},
	} {
		sub.ctx, sub.queue = ctx, make(chan delivery, 10)
		m.streams[name] = sub
	}
	send := func(event string, args ...any) {
		m.hostEvent(ctx, object{"type": "emit", "event": event, "args": args})
	}
	send("api-session/added", object{"sessionId": "root", "projections": object{"values": object{"title": "private"}}})
	send("api-session/removed", "root")
	send("api-session/status", "child", true)
	send("api-session/status", "root", false)
	send("commands/change")
	m.hostEvent(ctx, object{"type": "waterfall", "event": "approval/request", "eventId": "a", "agentId": "root"})
	for name, want := range map[string][]string{
		"list": {"sessions", "sessions", "status", "status"},
		"chat": {"status", "commands", "approval"},
		"goal": {"status"},
		"tool": {},
	} {
		queue := m.streams[name].queue
		if len(queue) != len(want) {
			t.Fatalf("wrong number of notifications for %s: %d", name, len(queue))
		}
		for _, kind := range want {
			e := (<-queue).host
			if e.Type != kind || kind == "sessions" && e.SessionID != "" {
				t.Fatalf("wrong event for %s: %s", name, e.Type)
			}
		}
	}
}

func TestSessionListReconnectEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	c, err := Login(ctx, base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	events := make(chan Event, 8)
	done := make(chan error, 1)
	go func() {
		done <- c.WatchSessions(ctx, func(e Event) { events <- e })
	}()
	wait := func(kind string) {
		t.Helper()
		select {
		case event := <-events:
			if event.Type != kind {
				t.Fatalf("received %s instead of %s", event.Type, kind)
			}
		case err := <-done:
			t.Fatalf("watcher ended before %s: %v", kind, err)
		case <-ctx.Done():
			t.Fatal("missing", kind)
		}
	}
	wait("ready")
	first, err := c.link(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first.socket.CloseNow()
	wait("ready")
	if _, err := c.Create(ctx, "", ""); err != nil {
		t.Fatal(err)
	}
	wait("sessions")
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
