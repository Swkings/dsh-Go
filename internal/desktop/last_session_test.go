package desktop

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/gateway"
	"github.com/Swkings/dsh-Go/internal/vault"
)

// Mirrors current_session_host_restore_test.dart: a different startup Host can
// skip a saved choice, but an explicit New Chat supersedes it globally.
func TestLastSessionSelection(t *testing.T) {
	store := new(memoryStore)
	connect := draftConnection(t, store)
	s, first := connect("pair:computer")
	if err := s.SaveLastSession(first.Scope, "one"); err != nil || bytes.Contains(store.data, []byte(first.Scope)) {
		t.Fatal("failed to save the host-owned selection", err)
	}
	other, local := connect("local")
	guest, tmp := connect("")
	if local.LastSessionID != "" || tmp.LastSessionID != "" || !errors.Is(guest.SaveLastSession(tmp.Scope, "guest"), errDisconnected) {
		t.Fatal("exposed a selection on another host")
	}
	s, next := connect("pair:computer")
	if next.LastSessionID != "one" || !errors.Is(s.SaveLastSession(first.Scope, ""), errDisconnected) {
		t.Fatal("lost a skipped choice or accepted a stale scope")
	}
	if err := other.SaveLastSession(local.Scope, ""); err != nil {
		t.Fatal(err)
	}
	if _, page := connect("pair:computer"); page.LastSessionID != "" {
		t.Fatal("New Chat did not supersede the previous choice")
	}
	if err := other.SaveLastSession(local.Scope, "one"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLastSession(next.Scope, "one"); err != nil {
		t.Fatal(err)
	}
	if _, page := connect("local"); page.LastSessionID != "" {
		t.Fatal("remembered two choices for identical session IDs")
	}
	if _, page := connect("pair:computer"); page.LastSessionID != "one" {
		t.Fatal("lost latest owner of identical session ID")
	}
}

func TestLastSessionStorage(t *testing.T) {
	store := &memoryStore{data: []byte(`[{"owner":"local","id":"one","text":"draft"}]`)}
	connect := draftConnection(t, store)
	s, page := connect("local")
	if err := s.SaveLastSession(page.Scope, "one"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSessionSeen(SessionSeen{Scope: page.Scope, Seen: map[string]int64{"one": 4}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDrafts(page.Scope, []DraftText{{Text: "new"}}); err != nil {
		t.Fatal(err)
	}
	s, next := connect("local")
	if len(next.Texts) != 2 || next.LastSessionID != "one" {
		t.Fatal("unrelated updates dropped a draft or selection")
	}
	if err := s.SaveLastSession(next.Scope, ""); err != nil {
		t.Fatal(err)
	}
	s, final := connect("local")
	marks, err := s.LoadSessionSeen()
	if err != nil || marks.Seen["one"] != 4 || len(final.Texts) != 2 || final.LastSessionID != "" {
		t.Fatal("clearing selection affected unrelated state", err)
	}
	store.locked = true
	if !errors.Is(s.SaveLastSession(final.Scope, "two"), vault.ErrUnavailable) {
		t.Fatal("hidden storage failure")
	}
	store.locked = false
	store.data = []byte("broken")
	if !errors.Is(s.SaveLastSession(final.Scope, "two"), vault.ErrInvalid) || string(store.data) != "broken" {
		t.Fatal("overwrote damaged storage")
	}
}

func TestLastSessionDisconnect(t *testing.T) {
	store := &delayedReplies{entered: make(chan struct{}), release: make(chan struct{})}
	s, _ := replyFixture(t, "a", store)
	scope := s.draftTarget().key
	done := make(chan error, 1)
	go func() { done <- s.SaveLastSession(scope, "one") }()
	select {
	case <-store.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("missing vault read")
	}
	// The fixture's zero-value client has no transport to close.
	s.client = nil
	s.Disconnect()
	close(store.release)
	if !errors.Is(<-done, errDisconnected) || store.data != nil {
		t.Fatal("late write after host switch")
	}
}

func TestLastSessionEngine(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	s, link := pairFixture(t, ctx)
	s.computers, s.drafts.store = new(memoryStore), new(memoryStore)
	u, _ := url.Parse(link)
	fp := gateway.ComputerFingerprint(u.Query().Get("k"))
	if _, err := s.ConnectLegacyPair(ctx, link, "Desktop", "", true, fp); err != nil {
		t.Fatal("isolated pairing failed")
	}
	id, err := s.Create(ctx, "", "")
	if err != nil || s.Rename(ctx, id, "Saved conversation") != nil {
		t.Fatal("unable to create an isolated session")
	}
	page, err := s.LoadDrafts()
	if err != nil || s.SaveLastSession(page.Scope, id) != nil {
		t.Fatal("isolated selection failed")
	}
	s.Disconnect()
	if _, err := s.ConnectSaved(ctx, fp[:16], false); err != nil {
		t.Fatal("isolated reconnect failed")
	}
	got, err := s.LoadDrafts()
	if err != nil || got.Scope == page.Scope || got.LastSessionID != id {
		t.Fatal("lost host selection on reconnect")
	}
	rows, err := s.Sessions(ctx)
	if err != nil || len(rows) != 1 || rows[0].SessionID != got.LastSessionID {
		t.Fatal("saved conversation is absent from host inventory")
	}
}
