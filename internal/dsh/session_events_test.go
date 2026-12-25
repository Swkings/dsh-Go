package dsh

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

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
