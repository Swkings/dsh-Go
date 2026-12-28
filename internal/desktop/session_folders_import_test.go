package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/gateway"
	"github.com/Swkings/dsh-Go/internal/vault"
)

func legacyDrawerPicker(raw string) func(error) ([]byte, error) {
	return func(error) ([]byte, error) { return []byte(raw), nil }
}

func TestLegacySessionFoldersPreview(t *testing.T) {
	s, _ := commandHost(t, func(_ context.Context, method string, _ commandObject) commandObject {
		if method != "session/list" {
			t.Error("unexpected history or write")
		}
		return commandObject{"ok": true, "value": commandObject{"items": []commandObject{
			{"sessionId": "a", "projections": commandObject{"values": commandObject{"title": "private title"}}},
			{"sessionId": "b"},
		}}}
	})
	ctx := t.Context()
	store := new(replyStore)
	s.drafts.store = store
	s.draftScope = newDraftScope("mobile")
	scope := s.draftScope.key
	view := `{"sort":"created","folders":[
		{"id":"private-id","name":"  家人👩‍💻  ","collapsed":true,"tint":0,"sessions":["a","b","b","unknown",7]},
		{"id":"private-id","name":"duplicate","sessions":["a"]},
		{"id":"f","name":"token=private-value","emoji":"📚","sessions":["b","b","unknown"]},
		{"id":"g","name":"ok","tint":8,"emoji":"private-emoji","sessions":[]},
		{"id":"ignored","name":" "}]}`
	prefs := `<map><string name="flutter.drawer.view.local.local">` + view + `</string>
		<string name="drawer.view.computer.this">{"folders":[]}</string>
		<string name="active_host">private-host</string></map>`
	pick := legacyDrawerPicker(prefs)
	preview, err := s.previewLegacySessionFolders(ctx, scope, pick)
	if err != nil || preview.Folders != 3 || preview.Sessions != 2 || preview.Skipped != 1 || preview.Masked != 1 ||
		preview.Sort != "created" || store.writes != 0 {
		t.Fatal("incorrect preview or premature write", err)
	}
	wire, _ := json.Marshal(preview)
	if bytes.Contains(wire, []byte("家人")) || bytes.Contains(wire, []byte("private")) {
		t.Fatal("preview exposed source labels")
	}
	if err := s.ApplyLegacySessionFolders(ctx, scope, preview.PreviewID, false); err != nil {
		t.Fatal(err)
	}
	page, err := s.LoadSessionFolders()
	if err != nil || page.Sort != "activity" || !page.CanImport || len(page.Folders) != 3 ||
		bytes.Contains(store.data, []byte("private")) || bytes.Contains(store.data, []byte("unknown")) {
		t.Fatal("changed sort or persisted unrelated data", err)
	}
	first, last, empty := page.Folders[0], page.Folders[1], page.Folders[2]
	if first.Name != "家人👩‍💻" || !first.Collapsed || first.Tint == nil || *first.Tint != 0 || !reflect.DeepEqual(first.SessionIDs, []string{"a"}) ||
		last.Name != "••••••" || last.Emoji != "📚" || !reflect.DeepEqual(last.SessionIDs, []string{"b"}) ||
		empty.Tint != nil || empty.Emoji != "" || len(empty.SessionIDs) != 0 {
		t.Fatal("legacy folder order, marks, or membership changed")
	}
	if err := s.ApplyLegacySessionFolders(ctx, scope, preview.PreviewID, true); !errors.Is(err, errDrawerExpired) {
		t.Fatal("confirmation was reusable")
	}
	if _, err := s.previewLegacySessionFolders(ctx, scope, pick); !errors.Is(err, errDrawerOccupied) {
		t.Fatal("preview allowed replacing existing folders")
	}
	if err := s.SaveSessionFolders(SessionFolders{Scope: scope}); err != nil {
		t.Fatal(err)
	}
	preview, err = s.previewLegacySessionFolders(ctx, scope, pick)
	if err != nil {
		t.Fatal(err)
	}
	store.locked = true
	if err := s.ApplyLegacySessionFolders(ctx, scope, preview.PreviewID, true); !errors.Is(err, vault.ErrUnavailable) {
		t.Fatal("lost storage failure")
	}
}

func TestLegacySessionFoldersPreferences(t *testing.T) {
	const key = "drawer.view.computer.this"
	for _, raw := range []string{`{}`, `[]`, `{"folders":[]}`, `{"drawer.view.local.local":{"folders":[]}}`, `{"drawer.view.computer.this":"damaged"}`} {
		if _, err := legacyDrawer([]byte(raw), key); !errors.Is(err, errDrawerFile) {
			t.Fatal("accepted a different or malformed view")
		}
	}
	names := []string{"sk-" + strings.Repeat("a", 25), "密钥：private", "Cookie: private", "dshgo://pair?private"}
	for _, name := range names {
		data, _ := json.Marshal(commandObject{key: commandObject{"folders": []commandObject{{"id": "f", "name": name}}}})
		page, err := legacyDrawer(data, key)
		if err != nil || len(page.Folders) != 1 || page.Folders[0].Name != "••••••" {
			t.Fatal("unsafe label retained")
		}
	}
}

func TestLegacySessionFoldersScope(t *testing.T) {
	ctx := t.Context()
	for _, owner := range []string{"", "ssh:user@server", "cloud:server", "direct:example"} {
		store := new(replyStore)
		s, _ := replyFixture(t, owner, store)
		scope := s.draftTarget().key
		if _, err := s.PreviewLegacySessionFolders(ctx, scope); !errors.Is(err, errDisconnected) && !errors.Is(err, errDrawerUnavailable) {
			t.Fatal("unidentified source allowed", err)
		}
		if store.reads != 0 || store.writes != 0 {
			t.Fatal("unrelated import touched the vault")
		}
	}
	s, _ := commandHost(t, func(context.Context, string, commandObject) commandObject {
		return commandObject{"ok": true, "value": commandObject{"items": []commandObject{}}}
	})
	store := new(replyStore)
	s.drafts.store = store
	s.draftScope = newDraftScope("local")
	scope := s.draftScope.key
	pick := legacyDrawerPicker(`{"drawer.view.computer.this":{"folders":[{"id":"f","name":"From old"}]}}`)
	first, err := s.previewLegacySessionFolders(ctx, scope, pick)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.previewLegacySessionFolders(ctx, scope, pick)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyLegacySessionFolders(ctx, scope, first.PreviewID, true); !errors.Is(err, errDrawerExpired) || store.writes != 0 {
		t.Fatal("used a replaced preview")
	}
	local := SessionFolders{Scope: scope, Folders: []SessionFolder{{ID: "new", Name: "Keep"}}}
	if err := s.SaveSessionFolders(local); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyLegacySessionFolders(ctx, scope, second.PreviewID, true); !errors.Is(err, errDrawerOccupied) || store.writes != 1 {
		t.Fatal("overwrote a folder added during confirmation")
	}
	if err := s.SaveSessionFolders(SessionFolders{Scope: scope}); err != nil {
		t.Fatal(err)
	}
	third, err := s.previewLegacySessionFolders(ctx, scope, pick)
	if err != nil {
		t.Fatal(err)
	}
	s.Disconnect()
	if err := s.ApplyLegacySessionFolders(ctx, scope, third.PreviewID, true); !errors.Is(err, errDisconnected) || store.writes != 2 {
		t.Fatal("used a preview after disconnect")
	}
}

func TestLegacySessionFoldersReadFailure(t *testing.T) {
	s, _ := commandHost(t, func(context.Context, string, commandObject) commandObject {
		return commandObject{"ok": false, "error": commandObject{"code": "gateway/forbidden", "message": "private"}}
	})
	s.draftScope = newDraftScope("mobile")
	scope := s.draftScope.key
	store := new(replyStore)
	s.drafts.store = store
	pick := legacyDrawerPicker(`{"drawer.view.local.local":{"folders":[{"id":"f","name":"One","sessions":["a"]}]}}`)
	if got, err := s.previewLegacySessionFolders(t.Context(), scope, pick); got != nil || !errors.Is(err, errDrawerList) || store.writes != 0 {
		t.Fatal("released unchecked folders or exposed host diagnostic")
	}
	if got, err := s.previewLegacySessionFolders(t.Context(), scope, func(error) ([]byte, error) { s.Disconnect(); return pick(nil) }); got != nil || !errors.Is(err, errDisconnected) {
		t.Fatal("used a picker after changing host")
	}
}

func TestLegacySessionFoldersEngine(t *testing.T) {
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
	if err != nil || s.Rename(ctx, id, "From archive") != nil {
		t.Fatal("unable to create an isolated session")
	}
	result, err := s.Tool(ctx, "workspace/archiveSession", commandObject{"request": commandObject{"sessionId": id, "stopActivity": false}})
	if err != nil || !reflect.DeepEqual(result.(commandObject)["archivedSessionIds"], []any{id}) {
		t.Fatal("test session was not archived")
	}
	page, err := s.LoadSessionFolders()
	if err != nil || !page.CanImport {
		t.Fatal("remembered computer cannot import", err)
	}
	key := "flutter.drawer.view.computer." + fp[:16]
	prefs, _ := json.Marshal(map[string]string{
		key:                                 `{"folders":[{"id":"f1","name":"📚","sessions":["` + id + `","other"]}],"sort":"created"}`,
		"flutter.drawer.view.computer.this": `{"folders":[]}`,
	})
	preview, err := s.previewLegacySessionFolders(ctx, page.Scope, legacyDrawerPicker(string(prefs)))
	if err != nil || preview.Sessions != 1 || preview.Skipped != 1 || preview.Folders != 1 {
		t.Fatal("missing archived member or included a foreign session", err)
	}
	if err := s.ApplyLegacySessionFolders(ctx, page.Scope, preview.PreviewID, true); err != nil {
		t.Fatal(err)
	}
	s.Disconnect()
	if _, err := s.ConnectSaved(ctx, fp[:16], false); err != nil {
		t.Fatal("isolated reconnect failed")
	}
	got, err := s.LoadSessionFolders()
	if err != nil || got.Scope == page.Scope || got.Sort != "created" || !got.CanImport || len(got.Folders) != 1 ||
		!reflect.DeepEqual(got.Folders[0].SessionIDs, []string{id}) {
		t.Fatal("lost confirmed assignments on reconnect", err)
	}
}
