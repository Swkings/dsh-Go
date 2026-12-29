package dsh

import (
	"context"
	"reflect"
	"slices"
	"testing"
)

func pinTestMux() *mux {
	m := &mux{ready: make(chan struct{})}
	close(m.ready)
	return m
}

func TestSessionPins(t *testing.T) {
	for _, pin := range []bool{true, false} {
		method := "workspace/unpinSession"
		ids := []string{"start", "fail", "stale", "other", "missing", "lost", "end"}
		want := slices.Clone(ids)
		if pin {
			method = "workspace/pinSession"
			slices.Reverse(want)
		}
		var calls []string
		c := profileClient(t, func(name string, args object) object {
			id := str(obj(args["request"])["sessionId"])
			if name != method || !reflect.DeepEqual(args, object{"request": object{"sessionId": id}}) {
				t.Fatal("pin operation changed its endpoint or request")
			}
			calls = append(calls, id)
			switch id {
			case "fail":
				return object{"ok": false, "error": object{"code": "gateway/forbidden", "message": "private details"}}
			case "lost":
				return nil
			case "missing":
				return object{"ok": true, "value": object{}}
			case "other":
				return object{"ok": true, "value": object{"pinnedSessionIds": []any{id, false}}}
			}
			pins := []string{"kept"}
			if (id == "stale") != pin {
				pins = append(pins, id)
			}
			return object{"ok": true, "value": object{"pinnedSessionIds": pins}}
		})
		c.mux = pinTestMux()
		if confirmed := c.SetSessionsPinned(t.Context(), ids, pin); confirmed != 2 || !slices.Equal(calls, want) {
			t.Fatal("wrong order, early exit or unverified confirmations")
		}
	}
}

func TestSessionPinsRetire(t *testing.T) {
	for _, change := range []string{"not-ready", "cancel", "reconnect"} {
		var c *Client
		ctx, cancel := context.WithCancel(t.Context())
		calls := 0
		c = profileClient(t, func(name string, args object) object {
			calls++
			if calls == 2 {
				if change == "cancel" {
					cancel()
				} else {
					c.mux = pinTestMux()
				}
			}
			return object{"ok": true, "value": object{"pinnedSessionIds": []string{}}}
		})
		c.mux = pinTestMux()
		want := 1
		if change == "not-ready" {
			c.mux.ready = make(chan struct{})
			want = 0
		}
		got := c.SetSessionsPinned(ctx, []string{"a", "b", "c"}, false)
		cancel()
		if got != want || calls != 2*want {
			t.Fatalf("%s allowed an old action or a late confirmation", change)
		}
	}
}
