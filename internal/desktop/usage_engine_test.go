package desktop

import (
	"context"
	"maps"
	"net/url"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestUsageEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	events := make(chan dsh.Event, 64)
	s := New(func(name string, v any) {
		if name == "chat" {
			select {
			case events <- v.(dsh.Event):
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal("test connection failed")
	}
	create := func() string {
		t.Helper()
		id, err := s.Create(ctx, "", "")
		if err != nil || id == "" {
			t.Fatal("session creation failed")
		}
		return id
	}

	nextUsage := func(id, scope string) dsh.Event {
		t.Helper()
		for {
			select {
			case <-ctx.Done():
				t.Fatal("missing session usage")
			case e := <-events:
				if e.Type == "disconnected" {
					t.Fatal("session disconnected")
				}
				if e.Type == "snapshot" {
					if scope != "" || e.SessionID != id || e.Scope == "" {
						t.Fatal("unexpected session scope")
					}
					scope = e.Scope
				}
				if scope != "" && e.Type == "usage" {
					if e.SessionID != id || e.Scope != scope {
						t.Fatal("usage crossed a session or scope")
					}
					if e.Usage != nil {
						return e
					}
				}
			}
		}
	}
	open := func(id string, want map[string]int64) string {
		t.Helper()
		if err := s.Watch(id, -1, watchConnection(t, s)); err != nil {
			t.Fatal("cannot follow isolated session")
		}
		event := nextUsage(id, "")
		if !maps.Equal(event.Usage, want) {
			t.Fatal("usage baseline does not belong to the selected session")
		}
		return event.Scope
	}
	empty := map[string]int64{
		"uncachedInput": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0,
		"systemTokens": 0, "toolsTokens": 0, "messageTokens": 0,
		"turns": 0, "llmMs": 0, "toolMs": 0,
	}
	id := create()
	first := open(id, empty)
	// The isolated profile has no provider credentials. The failed step still
	// publishes local context measurements without a billed token sample.
	if err := s.Send(ctx, id, "hello", "1dea8c9d-c739-40c2-a193-dd69ff4c8501", nil); err != nil {
		t.Fatal("prompt was not accepted")
	}
	update := nextUsage(id, first).Usage
	for update["turns"] == 0 {
		update = nextUsage(id, first).Usage
	}
	client, target, err := s.chatTarget(id)
	if err != nil || target.key != first {
		t.Fatal("usage target no longer bound to the first session")
	}
	type row = map[string]any
	raw, err := client.Call(ctx, "session/projections", row{"request": row{"sessionId": id}})
	if err != nil {
		t.Fatal("could not read host projections")
	}
	values := raw.(row)["values"].(row)
	want := maps.Clone(empty)
	for section, fields := range map[string][]string{
		"contextBreakdown": {"systemTokens", "toolsTokens", "messageTokens"},
		"contextPressure":  {"contextWindow"},
		"sessionStats":     {"turns", "llmMs", "toolMs"},
	} {
		for _, key := range fields {
			want[key] = int64(values[section].(row)[key].(float64))
		}
	}
	if want["turns"] != 1 || want["messageTokens"] <= 0 || want["contextWindow"] <= 0 || !maps.Equal(update, want) {
		t.Fatal("control update disagrees with host projections")
	}

	second := open(create(), empty)
	if target.ctx.Err() == nil || second == first {
		t.Fatal("switching did not retire the first control scope")
	}
	if reopened := open(id, want); reopened == first || reopened == second {
		t.Fatal("reused a retired control scope")
	}
}
