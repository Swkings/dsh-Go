package desktop

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Swkings/dsh-Go/internal/vault"
)

func TestWorkspaceOrganizationArchive(t *testing.T) {
	store := new(replyStore)
	store.data = []byte(`{"replyVersions":{},"workspaceSelection":{"a":"same"}}`)
	connect := draftConnection(t, store)
	s, _ := connect("a")
	initial, err := s.LoadWorkspaceSelection()
	if err != nil || initial.WorkspaceID != "same" || initial.Organization != nil {
		t.Fatal("legacy selection not loaded", err)
	}
	name := strings.Repeat("🧑‍💻", 24)
	initial.Organization = &WorkspaceOrganization{
		Pinned: []string{"other", "", "same", "other"},
		Groups: map[string]string{"same": "  Studio ", "other": name, "blank": " ", "long": name + "x"},
		Recent: []string{"/a", "/b", "/a", "", "/", "/c", "/d"},
	}
	if err := s.SaveWorkspaceSelection(initial); err != nil {
		t.Fatal(err)
	}
	expected := &WorkspaceOrganization{
		Pinned: []string{"other", "same"},
		Groups: map[string]string{"same": "Studio", "other": name},
		Recent: []string{"/a", "/b", "/", "/c"},
	}
	if err := s.SaveWorkspaceSelection(initial); err != nil || store.writes != 1 {
		t.Fatal("unmodified preferences rewritten", err)
	}
	// Selecting all conversations via the old contract keeps this Host's other preferences.
	if err := s.SaveWorkspaceSelection(WorkspaceSelection{Scope: initial.Scope}); err != nil {
		t.Fatal(err)
	}
	s, fresh := connect("a")
	if !errors.Is(s.SaveWorkspaceSelection(initial), errDisconnected) {
		t.Fatal("accepted stale handle")
	}
	restored, err := s.LoadWorkspaceSelection()
	if err != nil || restored.WorkspaceID != "" || !reflect.DeepEqual(restored.Organization, expected) {
		t.Fatal("organization lost without a selected workspace", err)
	}
	if err := s.SaveDrafts(fresh.Scope, []DraftText{{ID: "chat", Text: "draft"}}); err != nil {
		t.Fatal(err)
	}
	b, peer := connect("b")
	if other, err := b.LoadWorkspaceSelection(); err != nil || other.Organization != nil || !errors.Is(b.SaveWorkspaceSelection(restored), errDisconnected) {
		t.Fatal("shared layout across Hosts", err)
	}
	if err := b.SaveWorkspaceSelection(WorkspaceSelection{Scope: peer.Scope, WorkspaceID: "same",
		Organization: &WorkspaceOrganization{Groups: map[string]string{"same": "Second"}}}); err != nil {
		t.Fatal(err)
	}
	if again, err := s.LoadWorkspaceSelection(); err != nil || !reflect.DeepEqual(again, restored) {
		t.Fatal("another Host changed the layout", err)
	}
	restored.Organization = &WorkspaceOrganization{}
	if err := s.SaveWorkspaceSelection(restored); err != nil {
		t.Fatal(err)
	}
	archive, err := s.drafts.read()
	if err != nil || len(archive.Organization) != 1 || archive.Organization["b"].Groups["same"] != "Second" ||
		archive.Workspace["b"] != "same" || len(archive.Texts) != 1 || bytes.Contains(store.data, []byte(fresh.Scope)) {
		t.Fatal("clearing a layout changed other data or persisted a connection handle", err)
	}
}

func TestWorkspaceOrganizationStorageErrors(t *testing.T) {
	const broken = `{"replyVersions":{},"workspaceOrganization":{"a":{"groups":42}}}`
	store := new(replyStore)
	store.data = []byte(broken)
	s, _ := replyFixture(t, "a", store)
	update := WorkspaceSelection{Scope: s.draftTarget().key, Organization: &WorkspaceOrganization{Pinned: []string{"id"}}}
	if _, err := s.LoadWorkspaceSelection(); !errors.Is(err, vault.ErrInvalid) {
		t.Fatal("accepted damaged data", err)
	}
	if err := s.SaveWorkspaceSelection(update); !errors.Is(err, vault.ErrInvalid) || string(store.data) != broken {
		t.Fatal("overwrote damaged archive", err)
	}
}
