package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
	"github.com/Swkings/dsh-Go/internal/vault"
)

func unreadHost(t *testing.T, store vault.Store) (*Service, string) {
	t.Helper()
	s, _ := commandHost(t, func(_ context.Context, method string, _ commandObject) commandObject {
		if method != "session/list" {
			t.Error("unexpected host write or history request")
		}
		return commandObject{"ok": true, "value": commandObject{"items": []commandObject{
			{"sessionId": "explicit", "updatedAt": 15}, {"sessionId": "implicit", "updatedAt": 25},
			{"sessionId": "viewed", "updatedAt": 30}, {"sessionId": "old-read", "updatedAt": 40},
			{"sessionId": "new", "updatedAt": 45}, {"sessionId": "earlier", "updatedAt": 20},
			{"sessionId": "blank", "updatedAt": 30, "blank": true}, {"sessionId": "busy", "updatedAt": 30, "running": true},
			{"sessionId": "child", "updatedAt": 30, "origin": "subagent"}, {"sessionId": "side", "updatedAt": 30, "origin": "side"},
		}}}
	})
	s.draftScope = newDraftScope("local")
	s.drafts.store = store
	s.readPrefs = func(context.Context) ([]byte, error) {
		return os.ReadFile("../../app/test/drawer/drawer_seen.json")
	}
	return s, s.draftScope.key
}

func TestLegacyUnreadDart(t *testing.T) {
	ctx := t.Context()
	store := new(replyStore)
	s, scope := unreadHost(t, store)
	current := SessionSeen{Scope: scope, Baseline: new(int64(40)), Seen: map[string]int64{"viewed": 30}}
	if err := s.SaveSessionSeen(current); err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewLegacyUnread(ctx, scope)
	if err != nil || preview.Unread != 2 || preview.PreviewID == "" || store.writes != 1 {
		t.Fatal("incorrect preview or premature write", err)
	}
	wire, _ := json.Marshal(preview)
	if bytes.Contains(wire, []byte("explicit")) || bytes.Contains(wire, []byte("implicit")) {
		t.Fatal("preview exposed session IDs")
	}
	marks, err := s.ApplyLegacyUnread(ctx, scope, preview.PreviewID)
	if err != nil || !maps.Equal(marks, map[string]int64{"explicit": 10, "implicit": 20}) || store.writes != 2 {
		t.Fatal("incorrect or unverified changes", err)
	}
	if _, err := s.ApplyLegacyUnread(ctx, scope, preview.PreviewID); !errors.Is(err, errDrawerExpired) {
		t.Fatal("replayed a confirmation")
	}
	restored, _ := replyFixture(t, "local", store)
	page, err := restored.LoadSessionSeen()
	want := map[string]int64{"explicit": 10, "implicit": 20, "viewed": 30}
	if err != nil || *page.Baseline != 40 || !maps.Equal(page.Seen, want) {
		t.Fatal("old read markers hid a new message or replaced an explicit view", err)
	}
	if again, err := s.PreviewLegacyUnread(ctx, scope); err != nil || again.Unread != 0 || again.PreviewID != "" {
		t.Fatal("already restored markers offered again")
	}
}

func TestLegacyUnreadConfirmation(t *testing.T) {
	ctx := t.Context()
	store := new(replyStore)
	store.data = []byte(`{"replyVersions":{},"sessionSeen":{"local":{"baseline":40}}}`)
	s, scope := unreadHost(t, store)
	preview, err := s.PreviewLegacyUnread(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSessionSeen(SessionSeen{Scope: scope, Baseline: new(int64(40)), Seen: map[string]int64{"implicit": 25}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyLegacyUnread(ctx, scope, preview.PreviewID); !errors.Is(err, errDrawerExpired) || store.writes != 1 {
		t.Fatal("overwrote a view made after preview")
	}
	preview, err = s.PreviewLegacyUnread(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	s.readPrefs = func(context.Context) ([]byte, error) { return nil, nil }
	if got, err := s.PreviewLegacyUnread(ctx, scope); err != nil || got != nil {
		t.Fatal("cancellation", err)
	}
	if _, err := s.ApplyLegacyUnread(ctx, scope, preview.PreviewID); !errors.Is(err, errDrawerExpired) {
		t.Fatal("replaced preview survived")
	}
	s.readPrefs = func(context.Context) ([]byte, error) {
		return []byte(`<map><string name="flutter.drawer.seen.computer.this">{"baseline":30,"seen":{}}</string></map>`), nil
	}
	preview, err = s.PreviewLegacyUnread(ctx, scope)
	if err != nil || preview.Unread != 1 {
		t.Fatal("wrong XML preview", err)
	}
	s.drafts.store = &unverifiedReplyStore{replyStore{memoryStore: memoryStore{data: store.data}}}
	if got, err := s.ApplyLegacyUnread(ctx, scope, preview.PreviewID); !errors.Is(err, errUnreadUnconfirmed) || got != nil {
		t.Fatal("reported success without a readback", err)
	}
}

func TestLegacyUnreadBoundaries(t *testing.T) {
	ctx := t.Context()
	for _, owner := range []string{"", "direct:host", "ssh:host", "cloud:host"} {
		store := new(replyStore)
		s, _ := replyFixture(t, owner, store)
		s.readPrefs = func(context.Context) ([]byte, error) { t.Fatal("unexpected picker"); return nil, nil }
		if _, err := s.PreviewLegacyUnread(ctx, s.draftScope.key); err == nil || store.reads+store.writes != 0 {
			t.Fatal("unidentified host reached preferences")
		}
	}
	store := new(replyStore)
	s, scope := unreadHost(t, store)
	for _, raw := range []string{`{}`, `{"drawer.seen.local.local":{"baseline":5,"seen":{}}}`,
		`{"drawer.seen.computer.this":{"seen":{}}}`, `{"drawer.seen.computer.this":{"baseline":5,"seen":{"a":"x"}}}`} {
		s.readPrefs = func(context.Context) ([]byte, error) { return []byte(raw), nil }
		if _, err := s.PreviewLegacyUnread(ctx, scope); !errors.Is(err, errUnreadFile) {
			t.Fatal("accepted unrelated or malformed preferences", err)
		}
	}
	s.readPrefs = func(context.Context) ([]byte, error) { s.Disconnect(); return []byte("{}"), nil }
	if _, err := s.PreviewLegacyUnread(ctx, scope); !errors.Is(err, errDisconnected) || store.writes != 0 {
		t.Fatal("used a stale picker result")
	}
}

func TestLegacyUnreadEngine(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	base, token := testengine.Start(t)
	c, err := dsh.Login(ctx, base, token)
	if err != nil {
		t.Fatal("isolated login failed")
	}
	s := New(nil)
	defer s.Disconnect()
	s.replace(c, nil, "local")
	s.drafts.store = new(memoryStore)
	id, err := s.Create(ctx, "", "")
	if err != nil || c.Prompt(ctx, id, "isolated unread test", "8ec26d64-d9c1-430d-8c51-429f8ebea69c") != nil {
		t.Fatal("isolated prompt failed")
	}
	var latest int64
	for {
		rows, err := s.Sessions(ctx)
		if err != nil || len(rows) != 1 || rows[0].SessionID != id {
			t.Fatal("unexpected session inventory")
		}
		if !rows[0].Blank && !rows[0].Running {
			latest = rows[0].UpdatedAt
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	scope := s.draftTarget().key
	if err := s.SaveSessionSeen(SessionSeen{Scope: scope, Baseline: &latest}); err != nil {
		t.Fatal(err)
	}
	s.readPrefs = func(context.Context) ([]byte, error) {
		return json.Marshal(commandObject{"drawer.seen.computer.this": commandObject{"baseline": latest - 1, "seen": commandObject{}}})
	}
	preview, err := s.PreviewLegacyUnread(ctx, scope)
	if err != nil || preview.Unread != 1 {
		t.Fatal("missing unread conversation", err)
	}
	marks, err := s.ApplyLegacyUnread(ctx, scope, preview.PreviewID)
	if err != nil || marks[id] != latest-1 {
		t.Fatal("failed to restore the host read time", err)
	}
}
