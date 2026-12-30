package desktop

import (
	"context"
	"encoding/hex"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/Swkings/dsh-Go/internal/mobile"
)

func TestHomeShortcuts(t *testing.T) {
	var removed atomic.Bool
	s, _ := commandHost(t, func(_ context.Context, method string, _ commandObject) commandObject {
		if method != "session/list" {
			t.Errorf("unexpected action %q", method)
		}
		rows := []commandObject{
			{"sessionId": "blank", "blank": true},
			{"sessionId": "child", "origin": "subagent"},
			{"sessionId": "side", "origin": "side"},
			{"sessionId": "companion", "projections": commandObject{"values": commandObject{"agentPreset": "dsh-go-companion-full"}}},
		}
		if !removed.Load() {
			rows = append(rows, commandObject{"sessionId": "one"})
		}
		return commandObject{"ok": true, "value": commandObject{"items": rows}}
	})
	connection, err := s.PromptConnection()
	if err != nil {
		t.Fatal(err)
	}
	items := []mobile.HomeShortcut{{ID: "one", Title: "first"}, {ID: "two", Title: "second"}, {ID: "three", Title: "third"}}
	var published []mobile.HomeShortcut
	publish := func(recent []mobile.HomeShortcut) bool {
		published = recent
		return true
	}
	s.publishShortcuts("stale", items, 2, publish)
	if published != nil {
		t.Fatal("stale connection published")
	}
	s.publishShortcuts(connection, items, 2, publish)
	if len(published) != 2 || published[0].Title != "first" || published[1].Title != "second" || published[0].ID == published[1].ID {
		t.Fatal("wrong Home Screen items")
	}
	if err := s.publishShortcuts(connection, items, 3, publish); err != nil || len(published) != 3 {
		t.Fatal("missing Android recent", err)
	}
	if err := s.publishShortcuts(connection, items, 3, func([]mobile.HomeShortcut) bool { return false }); err == nil || err.Error() != "shortcut/unavailable" {
		t.Fatal("launcher rejection was treated as success", err)
	}
	selector := published[0].ID
	if raw, err := hex.DecodeString(selector); err != nil || len(raw) != 32 {
		t.Fatal("non-opaque identifier")
	}
	resolve := func(selector, want string) {
		t.Helper()
		id, err := s.ResolveHomeShortcut(t.Context(), connection, selector)
		if err != nil || id != want {
			t.Fatalf("expected %q, got %q (%v)", want, id, err)
		}
	}
	resolve(selector, "one")
	resolve(shortcutID("other", "one"), "")
	for _, id := range []string{"blank", "side", "child", "companion"} {
		resolve(shortcutID(s.draftScope.owner, id), "")
	}
	removed.Store(true)
	resolve(selector, "")
	removed.Store(false)
	s.mu.Lock()
	s.draftScope = newDraftScope("")
	s.mu.Unlock()
	s.publishShortcuts(connection, items, 2, publish)
	if published == nil || len(published) != 0 {
		t.Fatal("temporary pairing left titles on the Home Screen")
	}
	resolve(selector, "")
	s.Disconnect()
	if _, err := s.ResolveHomeShortcut(t.Context(), connection, selector); !errors.Is(err, errDisconnected) {
		t.Fatal("stale connection", err)
	}
}

func TestHomeShortcutHostChanged(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	s, _ := commandHost(t, func(ctx context.Context, method string, _ commandObject) commandObject {
		if method != "session/list" {
			t.Errorf("unexpected shortcut action %s", method)
		}
		close(started)
		select {
		case <-ctx.Done():
		case <-release:
		}
		return commandObject{"ok": true, "value": commandObject{"items": []commandObject{{"sessionId": "one"}}}}
	})
	connection, err := s.PromptConnection()
	if err != nil {
		t.Fatal(err)
	}
	key := shortcutID(s.draftScope.owner, "one")
	result := make(chan error, 1)
	go func() {
		_, err := s.ResolveHomeShortcut(t.Context(), connection, key)
		result <- err
	}()
	<-started
	s.Disconnect()
	close(release)
	if err := <-result; !errors.Is(err, errDisconnected) {
		t.Fatal("stale reply", err)
	}
}
