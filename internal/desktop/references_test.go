package desktop

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestReferencesContract(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	type object = map[string]any
	started, closed := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	const mention = "@[检查依赖](dsh-session:InMxIg)"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-refs", Value: "fixture"})
			w.WriteHeader(http.StatusSeeOther)
			return
		}
		calls.Add(1)
		var request struct {
			RPCID   string `json:"rpcId"`
			Method  string
			Payload struct{ Args object }
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		args := request.Payload.Args
		query, ok := args["query"].(string)
		if !ok || len(args) != 2 || args["agentId"] != "main" || r.URL.Path != "/api/"+request.Method {
			t.Error("unexpected reference RPC payload")
			return
		}
		result := object{"ok": true}
		switch request.Method {
		case "fileReferences/list":
			switch query {
			case " li ":
				result["value"] = []any{nil, object{"path": ""}, object{"path": "lib", "kind": "directory"},
					object{"path": "lib/a b.go", "kind": "file", "sessionId": "unused"}}
			case "denied":
				result = object{"ok": false, "error": object{"code": "gateway/forbidden", "message": "private query detail"}}
			case "absent":
				w.WriteHeader(http.StatusNotFound)
				return
			case "pending":
				close(started)
				select {
				case <-r.Context().Done():
					close(closed)
				case <-ctx.Done():
				}
				return
			default:
				t.Error("unexpected file query")
			}
		case "sessionReferenceResolver/candidates":
			if query != "" {
				t.Error("unexpected session query")
			}
			result["value"] = []object{
				{"sessionId": "main", "mention": "self"},
				{"sessionId": "s1", "displayTitle": "检查依赖", "label": "other", "sameWorkspace": true, "mention": mention},
				{"sessionId": "s2", "label": "no mention"},
				{"mention": "no id"},
			}
		default:
			t.Error("unexpected reference method")
		}
		json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": request.RPCID, "result": result})
	}))
	defer server.Close()
	s := New(nil)
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, server.URL+"/?token=fixture"); err != nil {
		t.Fatal(err)
	}
	st := &stream{ctx: ctx, cancel: cancel}
	s.streams["chat"] = st
	old := s.updateChatScope(st, "main", "snapshot")
	scope := s.updateChatScope(st, "main", "snapshot")
	if _, err := s.References(ctx, "main", old, "file", "stale"); !errors.Is(err, errDisconnected) {
		t.Fatal("accepted a stale snapshot")
	}
	if _, err := s.References(ctx, "other", scope, "session", "foreign"); !errors.Is(err, errDisconnected) {
		t.Fatal("accepted a different session")
	}
	if _, err := s.References(ctx, "main", scope, "session/list", "unused"); err == nil || err.Error() != "dsh/unsupported-operation" {
		t.Fatal("accepted a caller-selected endpoint")
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if _, err := s.References(canceled, "main", scope, "session", "discard"); !errors.Is(err, context.Canceled) || calls.Load() != 0 {
		t.Fatal("rejected queries reached the host")
	}
	files, err := s.References(ctx, "main", scope, "file", " li ")
	if err != nil || !slices.Equal(files, []Reference{{Path: "lib", Directory: true}, {Path: "lib/a b.go"}}) {
		t.Fatal("incorrect file references", err)
	}
	sessions, err := s.References(ctx, "main", scope, "session", "")
	if err != nil || !slices.Equal(sessions, []Reference{{SessionID: "s1", Title: "检查依赖", Mention: mention, SameWorkspace: true}}) {
		t.Fatal("incorrect session references", err)
	}
	for query, code := range map[string]string{"absent": "dsh/unsupported-operation", "denied": "gateway/forbidden"} {
		if _, err := s.References(ctx, "main", scope, "file", query); err == nil || err.Error() != code {
			t.Fatal("missing endpoint or private host error was mishandled")
		}
	}
	done := make(chan error, 1)
	go func() {
		rows, err := s.References(ctx, "main", scope, "file", "pending")
		if len(rows) != 0 {
			t.Error("returned stale candidate data")
		}
		done <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("missing pending request")
	}
	s.updateChatScope(st, "main", "reset")
	if err := <-done; !errors.Is(err, errDisconnected) {
		t.Fatal("query survived a scope change")
	}
	select {
	case <-closed:
	case <-ctx.Done():
		t.Fatal("host query was not canceled")
	}
}

func TestEngineReferences(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	snapshots := make(chan dsh.Event, 4)
	s := New(func(name string, data any) {
		if name == "chat" && data.(dsh.Event).Type == "snapshot" {
			select {
			case snapshots <- data.(dsh.Event):
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal(err)
	}
	workspace := filepath.Join(t.TempDir(), "project with spaces")
	if err := os.MkdirAll(filepath.Join(workspace, "notes folder", "child dir"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "notes folder", "a b.md"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	id, err := s.Create(ctx, workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.Create(ctx, workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	const title = "修复 登录] 问题"
	if err := s.Rename(ctx, other, title); err != nil {
		t.Fatal(err)
	}
	watch := func() string {
		t.Helper()
		if err := s.Watch(id, -1, watchConnection(t, s)); err != nil {
			t.Fatal(err)
		}
		select {
		case e := <-snapshots:
			if e.SessionID != id || e.Scope == "" {
				t.Fatal("missing reference scope")
			}
			return e.Scope
		case <-ctx.Done():
			t.Fatal("missing chat snapshot")
			return ""
		}
	}
	scope := watch()
	files, err := s.References(ctx, id, scope, "file", "notes folder/")
	if err != nil || !slices.Contains(files, Reference{Path: "notes folder/a b.md"}) ||
		!slices.Contains(files, Reference{Path: "notes folder/child dir", Directory: true}) {
		t.Fatal("missing file or folder containing spaces", err)
	}
	rows, err := s.References(ctx, id, scope, "session", "登录")
	encoded, _ := json.Marshal(other)
	mention := `@[修复 登录\] 问题](dsh-session:` + base64.RawURLEncoding.EncodeToString(encoded) + ")"
	if err != nil || len(rows) != 1 || rows[0] != (Reference{
		SessionID: other, Title: title, Cwd: workspace, SameWorkspace: true, Mention: mention,
	}) {
		t.Fatal("host session mention or workspace did not round-trip", err)
	}
	fresh := watch()
	if _, err := s.References(ctx, id, scope, "session", ""); !errors.Is(err, errDisconnected) {
		t.Fatal("replaced snapshot accepted")
	}
	empty, err := s.References(ctx, id, fresh, "session", "unused-marker-987654321")
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatal("no matches must return an empty array", err)
	}
}
