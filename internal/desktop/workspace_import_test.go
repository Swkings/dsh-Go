package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/gateway"
	"github.com/Swkings/dsh-Go/internal/vault"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func workspaceImportHost(t *testing.T, owner string, store vault.Store) (*Service, string) {
	t.Helper()
	s := New(nil)
	promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/remote.mux" {
			t.Error("unexpected host request")
			return
		}
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer ws.CloseNow()
		for {
			var frame commandObject
			if wsjson.Read(t.Context(), ws, &frame) != nil {
				return
			}
			var value commandObject
			switch frame["endpoint"] {
			case "$events":
				value = commandObject{"type": "ready", "clientId": "test"}
			case "workspace/follow":
				value = commandObject{"type": "replace", "value": commandObject{"items": []commandObject{
					{"workspaceId": "a"}, {"workspaceId": "b"}, {"workspaceId": "c"},
				}}}
			case nil:
				continue
			default:
				t.Error("import contacted an unrelated endpoint")
				return
			}
			if wsjson.Write(t.Context(), ws, commandObject{"type": "item", "streamId": frame["streamId"], "value": value}) != nil {
				return
			}
		}
	})
	t.Cleanup(s.Disconnect)
	s.drafts.store = store
	s.draftScope = newDraftScope(owner)
	s.readPrefs = func(context.Context) ([]byte, error) {
		return os.ReadFile("../../app/test/workspace/workspace_preferences.json")
	}
	return s, s.draftScope.key
}

func TestLegacyWorkspaceOrganizationDart(t *testing.T) {
	ctx := t.Context()
	store := new(replyStore)
	s, scope := workspaceImportHost(t, "local", store)
	initial := WorkspaceSelection{Scope: scope, WorkspaceID: "c", Organization: &WorkspaceOrganization{Recent: []string{"/keep"}}}
	if err := s.SaveWorkspaceSelection(initial); err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewLegacyWorkspaceOrganization(ctx, scope)
	if err != nil || preview == nil || preview.PreviewID == "" || preview.Pinned != 2 || preview.Grouped != 2 || preview.Skipped != 2 || store.writes != 1 {
		t.Fatal("incorrect preview or premature write", err)
	}
	wire, _ := json.Marshal(preview)
	if bytes.Contains(wire, []byte("开发")) || bytes.Contains(wire, []byte("old")) {
		t.Fatal("raw preferences exposed")
	}
	want := WorkspaceOrganization{Pinned: []string{"b", "a"}, Groups: map[string]string{"a": "开发👩‍💻", "c": "研究"}}
	result, err := s.ApplyLegacyWorkspaceOrganization(ctx, scope, preview.PreviewID)
	if err != nil || result == nil || !result.equal(want) || store.writes != 2 {
		t.Fatal("unverified import", err)
	}
	if _, err := s.ApplyLegacyWorkspaceOrganization(ctx, scope, preview.PreviewID); !errors.Is(err, errDrawerExpired) {
		t.Fatal("replayed confirmation", err)
	}
	if _, err := s.PreviewLegacyWorkspaceOrganization(ctx, scope); !errors.Is(err, errWorkspaceOccupied) {
		t.Fatal("permitted overwriting an existing layout", err)
	}
	restored, _ := replyFixture(t, "local", store)
	selection, err := restored.LoadWorkspaceSelection()
	want.Recent = []string{"/keep"}
	if err != nil || !selection.CanImport || selection.WorkspaceID != "c" || !selection.Organization.equal(want) ||
		bytes.Contains(store.data, []byte("missing")) || bytes.Contains(store.data, []byte("old")) {
		t.Fatal("changed the selection, recent folders or stored foreign data", err)
	}
}

func TestLegacyWorkspaceOrganizationBoundaries(t *testing.T) {
	ctx := t.Context()
	for _, owner := range []string{"", "direct:host", "ssh:host", "cloud:host"} {
		store := new(replyStore)
		s, _ := replyFixture(t, owner, store)
		s.readPrefs = func(context.Context) ([]byte, error) { t.Fatal("unexpected picker"); return nil, nil }
		scope := s.draftTarget().key
		if _, err := s.PreviewLegacyWorkspaceOrganization(ctx, scope); err == nil {
			t.Fatal("accepted an unidentified source")
		}
		if _, err := s.ApplyLegacyWorkspaceOrganization(ctx, scope, "stale"); err == nil || store.reads+store.writes != 0 {
			t.Fatal("unidentified source touched the vault")
		}
	}
	store := new(replyStore)
	s, scope := workspaceImportHost(t, "mobile", store)
	preview, err := s.PreviewLegacyWorkspaceOrganization(ctx, scope)
	if err != nil || preview.Pinned != 1 || preview.Grouped != 0 || preview.Skipped != 0 {
		t.Fatal("wrong device", err)
	}
	s.readPrefs = func(context.Context) ([]byte, error) { return nil, nil }
	if got, err := s.PreviewLegacyWorkspaceOrganization(ctx, scope); err != nil || got != nil {
		t.Fatal("picker cancellation", err)
	}
	if _, err := s.ApplyLegacyWorkspaceOrganization(ctx, scope, preview.PreviewID); !errors.Is(err, errDrawerExpired) {
		t.Fatal("accepted superseded preview")
	}
	for _, raw := range []string{`{}`, `{"workspaces.computer.this":{"pinned":["a"]}}`, `{"workspaces.local.local":"{"}`, `{"workspaces.local.local":{"selected":"a"}}`} {
		s.readPrefs = func(context.Context) ([]byte, error) { return []byte(raw), nil }
		if _, err := s.PreviewLegacyWorkspaceOrganization(ctx, scope); !errors.Is(err, errWorkspaceFile) {
			t.Fatal("accepted unrelated or corrupt preferences")
		}
	}
	s.readPrefs = func(context.Context) ([]byte, error) {
		return []byte(`<map><string name="flutter.workspaces.local.local">{"pinned":["missing",7],"groups":{"a":"密钥：","b":"` + strings.Repeat("x", 25) + `","c":"••••••"}}</string></map>`), nil
	}
	if got, err := s.PreviewLegacyWorkspaceOrganization(ctx, scope); err != nil || got.PreviewID != "" || got.Skipped != 5 {
		t.Fatal("empty or unsafe preferences allowed confirmation", err)
	}
	s.readPrefs = func(context.Context) ([]byte, error) { s.Disconnect(); return []byte("{}"), nil }
	if _, err := s.PreviewLegacyWorkspaceOrganization(ctx, scope); !errors.Is(err, errDisconnected) || store.writes != 0 {
		t.Fatal("stale picker accepted")
	}
}

func TestLegacyWorkspaceOrganizationConfirm(t *testing.T) {
	ctx := t.Context()
	store := new(replyStore)
	s, scope := workspaceImportHost(t, "pair:other", store)
	preview, err := s.PreviewLegacyWorkspaceOrganization(ctx, scope)
	if err != nil || preview.Pinned != 0 || preview.Grouped != 1 {
		t.Fatal("paired preference not found", err)
	}
	if err := s.SaveWorkspaceSelection(WorkspaceSelection{Scope: scope, Organization: &WorkspaceOrganization{Pinned: []string{"a"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyLegacyWorkspaceOrganization(ctx, scope, preview.PreviewID); !errors.Is(err, errWorkspaceOccupied) || store.writes != 1 {
		t.Fatal("overwrote a concurrent edit", err)
	}
	s.drafts.store = new(unverifiedReplyStore)
	preview, err = s.PreviewLegacyWorkspaceOrganization(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.ApplyLegacyWorkspaceOrganization(ctx, scope, preview.PreviewID); !errors.Is(err, errWorkspaceUnconfirmed) || got != nil {
		t.Fatal("confirmed without readback", err)
	}
}

func TestLegacyWorkspaceOrganizationEngine(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	s, link := pairFixture(t, ctx)
	store := new(replyStore)
	s.computers, s.drafts.store = new(memoryStore), store
	u, _ := url.Parse(link)
	fp := gateway.ComputerFingerprint(u.Query().Get("k"))
	if _, err := s.ConnectLegacyPair(ctx, link, "Desktop", "", true, fp); err != nil {
		t.Fatal("isolated pairing failed")
	}
	view, err := s.Tool(ctx, "workspace/create", commandObject{"request": commandObject{"path": t.TempDir()}})
	if err != nil {
		t.Fatal("workspace creation failed")
	}
	id := view.(commandObject)["workspace"].(commandObject)["workspaceId"].(string)
	raw, _ := json.Marshal(commandObject{"pinned": []string{id, id, "other"}, "groups": map[string]string{id: "Test"}})
	prefs, _ := json.Marshal(map[string]string{"flutter.workspaces.computer." + fp[:16]: string(raw)})
	s.readPrefs = func(context.Context) ([]byte, error) { return prefs, nil }
	scope := s.draftTarget().key
	preview, err := s.PreviewLegacyWorkspaceOrganization(ctx, scope)
	if err != nil || preview.Pinned != 1 || preview.Grouped != 1 || preview.Skipped != 2 {
		t.Fatal("workspace check failed", err)
	}
	if _, err := s.Tool(ctx, "workspace/delete", commandObject{"request": commandObject{"workspaceId": id}}); err != nil {
		t.Fatal("workspace removal failed")
	}
	if _, err := s.ApplyLegacyWorkspaceOrganization(ctx, scope, preview.PreviewID); !errors.Is(err, errDrawerExpired) || store.writes != 0 {
		t.Fatal("imported a removed workspace", err)
	}
	if got, err := s.PreviewLegacyWorkspaceOrganization(ctx, scope); err != nil || got.PreviewID != "" {
		t.Fatal("stale workspace still available", err)
	}
	s.Disconnect()
	if _, err := s.ConnectSaved(ctx, fp[:16], false); err != nil {
		t.Fatal("reconnect failed")
	}
	if _, err := s.PreviewLegacyWorkspaceOrganization(ctx, scope); !errors.Is(err, errDisconnected) {
		t.Fatal("accepted the previous connection")
	}
	page, err := s.LoadWorkspaceSelection()
	if err != nil || !page.CanImport || page.Organization != nil || !slices.Equal(store.data, []byte(nil)) {
		t.Fatal("stale preferences persisted", err)
	}
}
