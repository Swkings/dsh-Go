package dsh

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
)

func TestArchiveSessions(t *testing.T) {
	ids := []string{"a", "blank", "agent", "missing", "lost", "malformed", "absent", "failed", "already", "b"}
	var calls []string
	listed := 0
	c := profileClient(t, func(method string, args object) object {
		if method == "session/list" {
			id := ids[listed]
			listed++
			if id == "failed" {
				return nil
			}
			row := object{"sessionId": id, "running": true}
			switch id {
			case "blank":
				row["blank"] = true
			case "agent":
				row["origin"] = "subagent"
			case "missing":
				row["sessionId"] = "another"
			}
			return object{"ok": true, "value": object{"items": []any{row}}}
		}
		id := str(obj(args["request"])["sessionId"])
		if method != "workspace/archiveSession" || !reflect.DeepEqual(args, object{"request": object{"sessionId": id, "stopActivity": true}}) {
			t.Fatal("wrong archive operation or activity policy")
		}
		calls = append(calls, id)
		switch id {
		case "lost":
			return nil
		case "malformed":
			return object{"ok": true, "value": object{"archivedSessionIds": []any{id, false}}}
		case "absent":
			return object{"ok": true, "value": object{"archivedSessionIds": []string{"already"}}}
		}
		return object{"ok": true, "value": object{"archivedSessionIds": []string{id}}}
	})
	c.mux = pinTestMux()
	c.mux.listScope = "live"
	got, err := c.ArchiveSessions(t.Context(), "live", ids)
	if err != nil || listed != len(ids) || !slices.Equal(calls, []string{"a", "lost", "malformed", "absent", "b"}) ||
		!slices.Equal(got, []string{"a", "already", "b"}) {
		t.Fatal("archive did not revalidate each row, continue after failure or check membership")
	}
}

func TestArchiveSessionsRetire(t *testing.T) {
	for _, phase := range []string{"stale", "cancel", "reconnect", "late"} {
		var c *Client
		ctx, cancel := context.WithCancel(t.Context())
		var calls int
		c = profileClient(t, func(method string, args object) object {
			calls++
			if method == "session/list" {
				switch phase {
				case "cancel":
					cancel()
				case "reconnect":
					c.mux = pinTestMux()
				}
				return object{"ok": true, "value": object{"items": []any{object{"sessionId": "a"}}}}
			}
			c.mux = pinTestMux()
			return object{"ok": true, "value": object{"archivedSessionIds": []string{"a"}}}
		})
		c.mux = pinTestMux()
		c.mux.listScope = "live"
		want := 1
		if phase == "stale" {
			c.mux.listScope = "next"
			want = 0
		}
		if phase == "late" {
			want = 2
		}
		got, err := c.ArchiveSessions(ctx, "live", []string{"a", "b"})
		cancel()
		if !errors.Is(err, errDisconnected) || len(got) != 0 || calls != want {
			t.Fatalf("%s allowed a stale operation or confirmation", phase)
		}
	}
}

func verifyDelayedArchive(t *testing.T, ctx context.Context, c *Client, id string) {
	t.Helper()
	watch, stop := context.WithCancel(ctx)
	var scope string
	_ = c.WatchSessions(watch, func(event Event) {
		if event.Type == "ready" {
			scope = event.Scope
			stop()
		}
	})
	stop()
	if scope == "" {
		t.Fatal("expected live session scope")
	}
	ids, err := c.ArchiveSessions(ctx, scope, []string{"not-a-session", id})
	if err != nil || !slices.Equal(ids, []string{id}) {
		t.Fatal("Host did not confirm the imported conversation")
	}
	done := errors.New("workspace received")
	err = c.stream(ctx, "workspace/follow", nil, nil, "", func(d delivery) error {
		frame := obj(d.item)
		if frame["type"] != "baseline" || !slices.Equal(archiveIDs(obj(frame["value"])["archivedSessionIds"]), ids) {
			return errProtocol
		}
		return done
	})
	if !errors.Is(err, done) {
		t.Fatal("fresh workspace missed archive")
	}
	value, err := c.Call(ctx, "workspace/unarchiveSession", object{"request": object{"sessionId": id}})
	if remaining, ok := obj(value)["archivedSessionIds"].([]any); err != nil || !ok || len(remaining) != 0 {
		t.Fatal("Host did not restore archived conversation")
	}
}
