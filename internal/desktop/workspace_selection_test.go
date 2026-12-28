package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/vault"
)

func TestWorkspaceSelectionArchive(t *testing.T) {
	const legacy = `[{"owner":"a","id":"first","text":"keep"}]`
	store := new(replyStore)
	store.data = []byte(legacy)
	connect := draftConnection(t, store)
	s, drafts := connect("a")
	selected, err := s.LoadWorkspaceSelection()
	if err != nil || selected.Scope == "" || selected.Scope != drafts.Scope || selected.WorkspaceID != "" {
		t.Fatal("unexpected initial selection", err)
	}
	if err := s.SaveWorkspaceSelection(selected); err != nil || store.writes != 0 || string(store.data) != legacy {
		t.Fatal("no selection should leave old drafts alone", err)
	}
	selected.WorkspaceID = "团队/app"
	if err := s.SaveWorkspaceSelection(selected); err != nil {
		t.Fatal(err)
	}
	var old struct {
		Texts   []savedDraft          `json:"texts"`
		Replies map[string]ReplyIndex `json:"replyVersions"`
	}
	if json.Unmarshal(store.data, &old) != nil || old.Replies == nil || len(old.Texts) != 1 ||
		old.Texts[0].Text != "keep" || bytes.Contains(store.data, []byte(selected.Scope)) {
		t.Fatal("incompatible record or persisted connection handle")
	}
	var changes []DraftText
	for i := range 32 {
		changes = append(changes, DraftText{ID: strconv.Itoa(i), Text: "draft"})
	}
	if err := s.SaveDrafts(selected.Scope, changes); err != nil {
		t.Fatal(err)
	}
	drafts, err = s.LoadDrafts()
	if err != nil || len(drafts.Texts) != 30 || drafts.Texts[0].ID != "2" {
		t.Fatal("workspace changed the draft eviction limit", err)
	}
	for i := range changes {
		changes[i].Text = ""
	}
	if err := s.SaveDrafts(selected.Scope, changes); err != nil {
		t.Fatal(err)
	}
	s, drafts = connect("a")
	restored, err := s.LoadWorkspaceSelection()
	if err != nil || restored.WorkspaceID != selected.WorkspaceID || restored.Scope == selected.Scope || len(drafts.Texts) != 0 {
		t.Fatal("workspace lost with last draft", err)
	}
	if !errors.Is(s.SaveWorkspaceSelection(WorkspaceSelection{Scope: selected.Scope}), errDisconnected) {
		t.Fatal("accepted previous connection to the same Host")
	}
}

func TestWorkspaceSelectionOwners(t *testing.T) {
	store := new(memoryStore)
	connect := draftConnection(t, store)
	a, first := connect("a")
	pick := WorkspaceSelection{Scope: first.Scope, WorkspaceID: "first"}
	if err := a.SaveWorkspaceSelection(pick); err != nil {
		t.Fatal(err)
	}
	b, second := connect("b")
	if saved, err := b.LoadWorkspaceSelection(); err != nil || saved.WorkspaceID != "" ||
		!errors.Is(b.SaveWorkspaceSelection(pick), errDisconnected) {
		t.Fatal("crossed Host boundaries", err)
	}
	if err := b.SaveWorkspaceSelection(WorkspaceSelection{Scope: second.Scope, WorkspaceID: "other"}); err != nil {
		t.Fatal(err)
	}
	pick.WorkspaceID = "second"
	if err := a.SaveWorkspaceSelection(pick); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveDrafts(first.Scope, []DraftText{{ID: "p", Text: "keep"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveSessionSeen(SessionSeen{Scope: first.Scope, Seen: map[string]int64{"p": 7}}); err != nil {
		t.Fatal(err)
	}
	a.recordReply(a.replySession(), &ReplyFork{ParentSessionID: "p", ChildSessionID: "c"})
	if saved, err := a.LoadWorkspaceSelection(); err != nil || saved != pick {
		t.Fatal("selection lost on archive rewrite", err)
	}
	if err := a.SaveWorkspaceSelection(WorkspaceSelection{Scope: first.Scope}); err != nil {
		t.Fatal(err)
	}
	archive, err := a.drafts.read()
	if err != nil || len(archive.Workspace) != 1 || archive.Workspace["b"] != "other" ||
		len(archive.Texts) != 1 || archive.Texts[0].Text != "keep" || archive.Seen["a"].Seen["p"] != 7 ||
		len(archive.Replies["a"].Forks) != 1 {
		t.Fatal("forgetting a workspace changed unrelated data", err)
	}
	if err := b.SaveWorkspaceSelection(WorkspaceSelection{Scope: second.Scope}); err != nil ||
		bytes.Contains(store.data, []byte("workspaceSelection")) {
		t.Fatal("final workspace selection was not removed", err)
	}
}

func TestWorkspaceSelectionStorage(t *testing.T) {
	store := new(replyStore)
	guest, _ := replyFixture(t, "", store)
	if page, err := guest.LoadWorkspaceSelection(); err != nil || page != (WorkspaceSelection{}) ||
		!errors.Is(guest.SaveWorkspaceSelection(page), errDisconnected) || store.reads != 0 || store.writes != 0 {
		t.Fatal("temporary pairing touched the vault", err)
	}
	s, drafts := draftConnection(t, store)("a")
	update := WorkspaceSelection{Scope: drafts.Scope, WorkspaceID: "work"}
	store.locked = true
	if err := s.SaveWorkspaceSelection(update); !errors.Is(err, vault.ErrUnavailable) {
		t.Fatal("write failure hidden", err)
	}
	store.locked = false
	const broken = `{"replyVersions":{},"workspaceSelection":{"a":false}}`
	store.data = []byte(broken)
	if _, err := s.LoadWorkspaceSelection(); !errors.Is(err, vault.ErrInvalid) {
		t.Fatal("read damaged selection", err)
	}
	if err := s.SaveWorkspaceSelection(update); !errors.Is(err, vault.ErrInvalid) || string(store.data) != broken {
		t.Fatal("overwrote damaged archive", err)
	}
}

func TestWorkspaceSelectionDisconnect(t *testing.T) {
	for _, mode := range []string{"load", "save"} {
		t.Run(mode, func(t *testing.T) {
			store := &delayedReplies{entered: make(chan struct{}), release: make(chan struct{})}
			s, _ := replyFixture(t, "a", store)
			update := WorkspaceSelection{Scope: s.draftTarget().key, WorkspaceID: "work"}
			done := make(chan error, 1)
			go func() {
				if mode == "save" {
					done <- s.SaveWorkspaceSelection(update)
				} else {
					_, err := s.LoadWorkspaceSelection()
					done <- err
				}
			}()
			select {
			case <-store.entered:
			case <-time.After(5 * time.Second):
				t.Fatal("missing vault read")
			}
			// replyFixture uses a zero-value client without a transport to close.
			s.client = nil
			s.Disconnect()
			close(store.release)
			if !errors.Is(<-done, errDisconnected) || !errors.Is(s.SaveWorkspaceSelection(update), errDisconnected) || store.data != nil {
				t.Fatal("selection survived a disconnected handle")
			}
		})
	}
}
