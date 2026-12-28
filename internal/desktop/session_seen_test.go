package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"strconv"
	"testing"

	"github.com/Swkings/dsh-Go/internal/vault"
)

func TestSessionSeenLegacy(t *testing.T) {
	const legacy = `[{"owner":"a","id":"legacy","text":"keep"}]`
	store := &memoryStore{data: []byte(legacy)}
	connect := draftConnection(t, store)
	s, drafts := connect("a")
	page, err := s.LoadSessionSeen()
	if err != nil || page.Scope == "" || page.Scope != drafts.Scope || page.Baseline != nil || page.Seen == nil || len(page.Seen) != 0 || string(store.data) != legacy {
		t.Fatal("loading old drafts should not establish a baseline or rewrite the record", err)
	}
	page.Baseline = new(int64)
	for i := 0; i < 32; i++ {
		page.Seen[strconv.Itoa(i)] = int64(i)
	}
	if err := s.SaveSessionSeen(page); err != nil {
		t.Fatal(err)
	}
	var old struct {
		Texts   []savedDraft          `json:"texts"`
		Replies map[string]ReplyIndex `json:"replyVersions"`
	}
	if json.Unmarshal(store.data, &old) != nil || old.Replies == nil || len(old.Texts) != 1 || old.Texts[0].Text != "keep" || bytes.Contains(store.data, []byte(page.Scope)) {
		t.Fatal("incompatible archive or persisted connection handle")
	}
	if err := s.SaveDrafts(page.Scope, []DraftText{{Text: "new"}}); err != nil {
		t.Fatal(err)
	}
	s.recordReply(s.replySession(), &ReplyFork{ParentSessionID: "p", ChildSessionID: "c"})
	s, _ = connect("a")
	got, err := s.LoadSessionSeen()
	if err != nil || got.Scope == page.Scope || got.Baseline == nil || *got.Baseline != 0 || !maps.Equal(got.Seen, page.Seen) {
		t.Fatal("read markers lost during draft or version edits", err)
	}
	if err := s.SaveSessionSeen(page); !errors.Is(err, errDisconnected) {
		t.Fatal("accepted scope from a previous connection to the same owner", err)
	}
}

func TestSessionSeenOwners(t *testing.T) {
	store := &memoryStore{data: []byte(`{"texts":[{"owner":"a","id":"p","text":"keep"}],"replyVersions":{"a":{"forks":[{"parentSessionId":"p","childSessionId":"c"}],"recent":["c"]}}}`)}
	connect := draftConnection(t, store)
	a, first := connect("a")
	baseline := int64(17)
	update := SessionSeen{Scope: first.Scope, Baseline: &baseline, Seen: map[string]int64{"p": 8, "c": 29}}
	if err := a.SaveSessionSeen(update); err != nil {
		t.Fatal(err)
	}
	b, second := connect("b")
	empty, err := b.LoadSessionSeen()
	if err != nil || empty.Baseline != nil || len(empty.Seen) != 0 || !errors.Is(b.SaveSessionSeen(update), errDisconnected) {
		t.Fatal("crossed owners", err)
	}
	if err := b.SaveSessionSeen(SessionSeen{Scope: second.Scope, Seen: map[string]int64{"c": 31}}); err != nil {
		t.Fatal(err)
	}
	delete(update.Seen, "c")
	if err := a.SaveSessionSeen(update); err != nil {
		t.Fatal(err)
	}
	a, drafts := connect("a")
	got, err := a.LoadSessionSeen()
	if err != nil || got.Baseline == nil || *got.Baseline != baseline || !maps.Equal(got.Seen, update.Seen) {
		t.Fatal("did not replace just the current owner's snapshot", err)
	}
	index, err := a.ReplyVersions(a.replySession().connection)
	if err != nil || len(index.Forks) != 1 || index.Forks[0].ChildSessionID != "c" || len(index.Recent) != 1 || index.Recent[0] != "c" || len(drafts.Texts) != 1 || drafts.Texts[0].Text != "keep" {
		t.Fatal("changed old reply index or drafts", err)
	}
	other, err := b.LoadSessionSeen()
	if err != nil || other.Baseline != nil || len(other.Seen) != 1 || other.Seen["c"] != 31 {
		t.Fatal("overwrote another owner", err)
	}
}

func TestSessionSeenDisconnected(t *testing.T) {
	store := new(memoryStore)
	s, _ := draftConnection(t, store)("a")
	page, err := s.LoadSessionSeen()
	if err != nil || page.Scope == "" {
		t.Fatal("missing active handle", err)
	}
	// draftConnection uses a zero-value client with no transport to close.
	s.client = nil
	s.Disconnect()
	if !errors.Is(s.SaveSessionSeen(page), errDisconnected) || store.data != nil {
		t.Fatal("saved after disconnect")
	}
	guest, _ := draftConnection(t, store)("")
	store.data = []byte("broken")
	empty, err := guest.LoadSessionSeen()
	if err != nil || empty.Scope != "" || empty.Seen == nil || !errors.Is(guest.SaveSessionSeen(empty), errDisconnected) || string(store.data) != "broken" {
		t.Fatal("temporary pairing used persistent storage", err)
	}
}

func TestSessionSeenStorageErrors(t *testing.T) {
	store := &memoryStore{locked: true}
	s, drafts := draftConnection(t, store)("a")
	update := SessionSeen{Scope: drafts.Scope, Seen: map[string]int64{"p": 3}}
	if err := s.SaveSessionSeen(update); !errors.Is(err, vault.ErrUnavailable) {
		t.Fatal("hidden write error", err)
	}
	store.locked = false
	const broken = `{"replyVersions":{},"sessionSeen":{"a":{"seen":{"p":"invalid"}}}}`
	store.data = []byte(broken)
	if _, err := s.LoadSessionSeen(); !errors.Is(err, vault.ErrInvalid) {
		t.Fatal("read a damaged archive", err)
	}
	if err := s.SaveSessionSeen(update); !errors.Is(err, vault.ErrInvalid) || string(store.data) != broken {
		t.Fatal("overwrote a damaged archive", err)
	}
}
