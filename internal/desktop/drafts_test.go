package desktop

import (
	"bytes"
	"errors"
	"strconv"
	"testing"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/vault"
)

func TestDraftSocialInvite(t *testing.T) {
	store := &memoryStore{data: []byte(`[{"Owner":"a","id":"legacy","text":"https://go.chimneys.ai/f#v1.example"}]`)}
	s := New(nil)
	s.drafts.store = store
	s.replace(&dsh.Client{}, nil, "a")
	page, err := s.LoadDrafts()
	if err != nil || len(page.Texts) != 0 {
		t.Fatal("restored an invite from a previous installation", err)
	}
	const safe = "https://go.dshtui.com/f"
	if err := s.SaveDrafts(page.Scope, []DraftText{
		{ID: "legacy", Text: "DSHGO://GO.DSHTUI.COM/f#v1.example.part"},
		{ID: "new", Text: "https://go.chimneys.ai/f#v1.example"},
		{ID: "link", Text: safe},
	}); err != nil {
		t.Fatal(err)
	}
	page, err = s.LoadDrafts()
	if err != nil || len(page.Texts) != 1 || page.Texts[0].Text != safe || bytes.Contains(store.data, []byte("#v1.")) {
		t.Fatal("unexpected persisted drafts", err)
	}
}

func TestDraftPersistence(t *testing.T) {
	store := new(memoryStore)
	connect := func(owner string) (*Service, DraftPage) {
		t.Helper()
		s := New(nil)
		s.drafts.store = store
		s.replace(&dsh.Client{}, nil, owner)
		page, err := s.LoadDrafts()
		if err != nil {
			t.Fatal(err)
		}
		return s, page
	}
	s, first := connect("a")
	var changes []DraftText
	for i := 0; i < 32; i++ {
		changes = append(changes, DraftText{ID: strconv.Itoa(i), Text: "draft"})
	}
	changes = append(changes, DraftText{ID: "1", Text: "changed"}, DraftText{Text: "new conversation"})
	if err := s.SaveDrafts(first.Scope, changes); err != nil {
		t.Fatal(err)
	}
	other, second := connect("b")
	if len(second.Texts) != 0 || second.Scope == first.Scope {
		t.Fatal("crossed hosts")
	}
	if err := other.SaveDrafts(first.Scope, changes); !errors.Is(err, errDisconnected) {
		t.Fatal("accepted stale edit")
	}
	if err := other.SaveDrafts(second.Scope, []DraftText{{Text: "another draft"}}); err != nil {
		t.Fatal(err)
	}
	s, restored := connect("a")
	if restored.Scope == first.Scope || len(restored.Texts) != 29 || restored.Texts[0].ID != "5" || restored.Texts[27].Text != "changed" || restored.Texts[28].Text != "new conversation" {
		t.Fatal("incorrect order, lifetime or host scope")
	}
	if err := s.SaveDrafts(restored.Scope, []DraftText{{ID: "1"}, {}}); err != nil {
		t.Fatal(err)
	}
	_, after := connect("a")
	if len(after.Texts) != 27 || after.Texts[26].ID != "31" {
		t.Fatal("cleared drafts came back")
	}
	guest, page := connect("")
	if page.Scope != "" || len(page.Texts) != 0 || guest.SaveDrafts("", changes) != errDisconnected {
		t.Fatal("temporary pairing was saved")
	}
	store.locked = true
	if err := s.SaveDrafts(restored.Scope, changes); !errors.Is(err, vault.ErrUnavailable) {
		t.Fatal("write error hidden")
	}
	store.data = []byte("broken")
	if _, err := s.LoadDrafts(); !errors.Is(err, vault.ErrInvalid) {
		t.Fatal("bad data read")
	}
	if err := s.SaveDrafts(restored.Scope, changes); !errors.Is(err, vault.ErrInvalid) || string(store.data) != "broken" {
		t.Fatal("corrupt record overwritten")
	}
}
