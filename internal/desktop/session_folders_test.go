package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/vault"
)

func TestSessionFoldersArchive(t *testing.T) {
	const legacy = `[{"owner":"a","id":"p","text":"keep"}]`
	store := new(replyStore)
	store.data = []byte(legacy)
	connect := draftConnection(t, store)
	s, drafts := connect("a")
	page, err := s.LoadSessionFolders()
	if err != nil || page.Scope == "" || page.Scope != drafts.Scope || page.Folders == nil || len(page.Folders) != 0 {
		t.Fatal("initial folders", err)
	}
	if err := s.SaveSessionFolders(page); err != nil || store.writes != 0 || string(store.data) != legacy {
		t.Fatal("empty folders rewrote legacy drafts", err)
	}
	first, last := 0, 7
	page.Folders = []SessionFolder{
		{ID: "z", Name: "Books", Tint: &first, SessionIDs: []string{"p", "archived"}},
		{ID: "a", Name: "Books", Tint: &last, Emoji: "📚", Collapsed: true, SessionIDs: []string{}},
	}
	if err := s.SaveSessionFolders(page); err != nil {
		t.Fatal(err)
	}
	var old struct {
		Texts   []savedDraft          `json:"texts"`
		Replies map[string]ReplyIndex `json:"replyVersions"`
	}
	if json.Unmarshal(store.data, &old) != nil || old.Replies == nil || len(old.Texts) != 1 ||
		old.Texts[0].Text != "keep" || bytes.Contains(store.data, []byte(page.Scope)) {
		t.Fatal("incompatible archive or persisted connection handle")
	}
	if err := s.SaveDrafts(page.Scope, []DraftText{{ID: "p"}}); err != nil {
		t.Fatal(err)
	}
	s, _ = connect("a")
	got, err := s.LoadSessionFolders()
	if err != nil || got.Scope == page.Scope || !reflect.DeepEqual(got.Folders, page.Folders) ||
		!errors.Is(s.SaveSessionFolders(page), errDisconnected) {
		t.Fatal("folder-only archive or scope rotation", err)
	}
	b, other := connect("b")
	if empty, err := b.LoadSessionFolders(); err != nil || len(empty.Folders) != 0 || !errors.Is(b.SaveSessionFolders(got), errDisconnected) {
		t.Fatal("folders crossed Hosts", err)
	}
	if err := b.SaveSessionFolders(SessionFolders{Scope: other.Scope, Folders: page.Folders}); err != nil {
		t.Fatal(err)
	}
	got.Folders = []SessionFolder{{ID: "a", Name: "Reading", SessionIDs: []string{"archived", "p"}}}
	done := make(chan error, 2)
	go func() { done <- s.SaveSessionFolders(got) }()
	go func() { done <- s.SaveSessionSeen(SessionSeen{Scope: got.Scope, Seen: map[string]int64{"p": 2}}) }()
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SaveWorkspaceSelection(WorkspaceSelection{Scope: got.Scope, WorkspaceID: "work"}); err != nil {
		t.Fatal(err)
	}
	s.recordReply(s.replySession(), &ReplyFork{ParentSessionID: "p", ChildSessionID: "c"})
	if restored, err := s.LoadSessionFolders(); err != nil || !reflect.DeepEqual(restored, got) {
		t.Fatal("lost moved members or folder order", err)
	}
	if err := s.SaveSessionFolders(SessionFolders{Scope: got.Scope}); err != nil {
		t.Fatal(err)
	}
	record, err := s.drafts.read()
	if err != nil || len(record.Folders) != 1 || !reflect.DeepEqual(record.Folders["b"], page.Folders) ||
		record.Seen["a"].Seen["p"] != 2 || record.Workspace["a"] != "work" || len(record.Replies["a"].Forks) != 1 {
		t.Fatal("emptying folders changed unrelated data", err)
	}
	if err := b.SaveSessionFolders(SessionFolders{Scope: other.Scope}); err != nil || bytes.Contains(store.data, []byte("sessionFolders")) {
		t.Fatal("last folders not removed", err)
	}
}

func TestSessionFoldersDrawerRules(t *testing.T) {
	s, page := draftConnection(t, new(memoryStore))("a")
	prefix := strings.Repeat("a", 19)
	low, high := -1, 8
	update := SessionFolders{Scope: page.Scope, Folders: []SessionFolder{
		{ID: "bad", Name: "  "}, {Name: "no id"},
		{ID: "1", Name: "  " + prefix + "👩‍💻extra", Tint: &low, SessionIDs: []string{"a", "c", "b", "a"}},
		{ID: "2", Name: prefix + "e\u0301more", Tint: &high, SessionIDs: []string{"c", "hidden"}},
		{ID: "1", Name: "duplicate", SessionIDs: []string{"hidden"}},
		{ID: "empty", Name: "  Trim  "},
	}}
	if err := s.SaveSessionFolders(update); err != nil {
		t.Fatal(err)
	}
	want := []SessionFolder{
		{ID: "1", Name: prefix + "👩‍💻", SessionIDs: []string{"a", "b"}},
		{ID: "2", Name: prefix + "e\u0301", SessionIDs: []string{"c", "hidden"}},
		{ID: "empty", Name: "Trim", SessionIDs: []string{}},
	}
	if got, err := s.LoadSessionFolders(); err != nil || !reflect.DeepEqual(got.Folders, want) {
		t.Fatal("folder membership, identity palette or grapheme limits differ from DrawerView", err)
	}
}

func TestSessionFoldersStorage(t *testing.T) {
	store := new(replyStore)
	guest, _ := replyFixture(t, "", store)
	if page, err := guest.LoadSessionFolders(); err != nil || page.Scope != "" || page.Folders == nil ||
		!errors.Is(guest.SaveSessionFolders(page), errDisconnected) || store.reads != 0 || store.writes != 0 {
		t.Fatal("temporary pairing touched storage", err)
	}
	s, drafts := draftConnection(t, store)("a")
	update := SessionFolders{Scope: drafts.Scope, Folders: []SessionFolder{{ID: "f", Name: "Folder"}}}
	store.locked = true
	if err := s.SaveSessionFolders(update); !errors.Is(err, vault.ErrUnavailable) {
		t.Fatal("write failure hidden", err)
	}
	store.locked = false
	const broken = `{"replyVersions":{},"sessionFolders":{"a":[{"tint":"bad"}]}}`
	store.data = []byte(broken)
	if _, err := s.LoadSessionFolders(); !errors.Is(err, vault.ErrInvalid) {
		t.Fatal("loaded damaged archive", err)
	}
	if err := s.SaveSessionFolders(update); !errors.Is(err, vault.ErrInvalid) || string(store.data) != broken {
		t.Fatal("overwrote damaged archive", err)
	}
}

func TestSessionFoldersDisconnect(t *testing.T) {
	for _, op := range []string{"load", "save"} {
		t.Run(op, func(t *testing.T) {
			store := &delayedReplies{entered: make(chan struct{}), release: make(chan struct{})}
			s, _ := replyFixture(t, "a", store)
			page := SessionFolders{Scope: s.draftTarget().key, Folders: []SessionFolder{{ID: "a", Name: "Work"}}}
			done := make(chan error, 1)
			go func() {
				if op == "save" {
					done <- s.SaveSessionFolders(page)
				} else {
					_, err := s.LoadSessionFolders()
					done <- err
				}
			}()
			select {
			case <-store.entered:
			case <-time.After(5 * time.Second):
				t.Fatal("no vault read")
			}
			// The fixture's zero-value client has no transport to close.
			s.client = nil
			s.Disconnect()
			close(store.release)
			if !errors.Is(<-done, errDisconnected) || store.data != nil {
				t.Fatal("used a stale connection handle")
			}
		})
	}
}
