package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

type commandObject = map[string]any

func commandHost(t *testing.T, handle func(context.Context, string, commandObject) commandObject) (*Service, *stream) {
	t.Helper()
	s := New(nil)
	promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
		var rpc struct {
			RPCID   string `json:"rpcId"`
			Method  string
			Payload struct{ Args commandObject }
		}
		if json.NewDecoder(r.Body).Decode(&rpc) != nil || r.URL.Path != "/api/"+rpc.Method {
			t.Error("unexpected command request")
			return
		}
		result := handle(r.Context(), rpc.Method, rpc.Payload.Args)
		if result == nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		json.NewEncoder(w).Encode(commandObject{"type": "server-response", "rpcId": rpc.RPCID, "result": result})
	})
	t.Cleanup(func() { s.ServiceShutdown() })
	ctx, cancel := context.WithCancel(t.Context())
	st := &stream{ctx: ctx, cancel: cancel}
	s.streams["chat"] = st
	s.updateChatScope(st, "main", "snapshot")
	return s, st
}

func TestCommands(t *testing.T) {
	type obj = commandObject
	var writes, skillReads atomic.Int32
	var denyList atomic.Bool
	refused := obj{"ok": false, "error": obj{"code": "gateway/forbidden", "message": "private diagnostics"}}
	s, st := commandHost(t, func(_ context.Context, method string, args obj) obj {
		switch method {
		case "commands/list":
			if !reflect.DeepEqual(args, obj{"agentId": "main"}) {
				t.Error("wrong command target")
			}
			if denyList.Load() {
				return refused
			}
			return obj{"ok": true, "value": []obj{{"name": "plan"}, {"name": "plan"}, {"name": "export"}, {"name": "new"}}}
		case "skills/list":
			if !reflect.DeepEqual(args, obj{"request": obj{"sessionId": "main"}}) {
				t.Error("wrong skill target")
			}
			if skillReads.Add(1) > 1 {
				return refused
			}
			return obj{"ok": true, "value": obj{"skills": []obj{
				{"name": "PLAN"}, {"name": "model"}, {}, {"name": "recipe", "description": "project skill", "path": "private"}, {"name": "Recipe"},
			}}}
		case "commands/execute":
			writes.Add(1)
			switch args["line"] {
			case "/plan refused":
				return refused
			case "/plan lost":
				return nil
			case "/plan invalid":
				return obj{"ok": true, "value": obj{"result": false}}
			case "/plan error":
				return obj{"ok": true, "value": obj{"commandId": "one", "result": obj{"kind": "error", "text": "usage"}}}
			}
		}
		t.Error("unexpected command dispatch")
		return nil
	})
	scope, ctx := st.chat.key, t.Context()
	want := []dsh.CommandInfo{{Name: "plan"}, {Name: "recipe", Description: "project skill", Skill: true, TakesInput: true}}
	for _, count := range []int{2, 1} {
		rows, err := s.Commands(ctx, "main", scope)
		if err != nil || !slices.Equal(rows, want[:count]) {
			t.Fatal("unexpected catalog, skill fallback or row precedence", err)
		}
	}
	for _, line := range []string{"hello", "/", "/export", "/new", "/recipe run", "/unknown"} {
		if _, err := s.ExecuteCommand(ctx, "main", scope, line); err == nil || err.Error() != "dsh/command-unrecognized" {
			t.Fatal("accepted an app command, a skill or an unknown command")
		}
	}
	for _, tc := range []struct{ line, code string }{
		{"/plan refused", "dsh/command-rejected"},
		{"/plan lost", "dsh/command-outcome-unknown"},
		{"/plan invalid", "dsh/command-outcome-unknown"},
	} {
		if _, err := s.ExecuteCommand(ctx, "main", scope, tc.line); err == nil || err.Error() != tc.code {
			t.Fatal("expected stable command error", tc.code)
		}
	}
	result, err := s.ExecuteCommand(ctx, "main", scope, "/plan error")
	if err != nil || result != (dsh.CommandResult{CommandID: "one", Kind: "error", Text: "usage"}) {
		t.Fatal("lost user-facing command result")
	}
	denyList.Store(true)
	if _, err := s.ExecuteCommand(ctx, "main", scope, "/plan"); err == nil || err.Error() != "dsh/command-unavailable" {
		t.Fatal("ignored live catalog failure")
	}
	if writes.Load() != 4 || skillReads.Load() != 2 {
		t.Fatal("replayed write or read skills when executing a command")
	}
}

func TestCommandAdmissionDenials(t *testing.T) {
	for _, tc := range []struct{ code, want string }{
		{"remote-access/denied", "dsh/command-rejected"},
		{"gateway/forbidden", "dsh/command-rejected"},
		{"gateway/internal", "dsh/command-outcome-unknown"},
		{"gateway/cancelled", "dsh/command-outcome-unknown"},
		{"plugin/failure", "dsh/command-outcome-unknown"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			var writes atomic.Int32
			s, st := commandHost(t, func(_ context.Context, method string, _ commandObject) commandObject {
				if method == "commands/list" {
					return commandObject{"ok": true, "value": []commandObject{{"name": "plan"}}}
				}
				if method != "commands/execute" || writes.Add(1) != 1 {
					t.Error("unexpected command dispatch")
				}
				return commandObject{"ok": false, "error": commandObject{"code": tc.code, "message": "private diagnostic"}}
			})
			_, err := s.ExecuteCommand(t.Context(), "main", st.chat.key, "/plan")
			if err == nil || err.Error() != tc.want || writes.Load() != 1 {
				t.Fatal("wrong classification, leaked diagnostics or repeated command")
			}
		})
	}
}

func TestCommandSettingsBoundary(t *testing.T) {
	type obj = commandObject
	allowed := obj{"line": "/permission read only", "agentId": "main", "submittedAttachments": []any{}}
	reply := obj{"commandId": "one", "result": obj{"kind": "success", "text": "applied"}}
	var calls atomic.Int32
	s, _ := commandHost(t, func(_ context.Context, method string, args obj) obj {
		if method != "commands/execute" || !reflect.DeepEqual(args, allowed) || calls.Add(1) != 1 {
			t.Error("unexpected settings command")
		}
		return obj{"ok": true, "value": reply}
	})
	s.Unwatch(watchConnection(t, s))
	for _, args := range []obj{
		{"agentId": "main", "line": "/plan", "submittedAttachments": []any{}},
		{"agentId": "main", "line": "/permission x\n/plan", "submittedAttachments": []any{}},
		{"agentId": "main", "line": "/permission ", "submittedAttachments": []any{}},
		{"agentId": "  ", "line": "/permission x", "submittedAttachments": []any{}},
		{"agentId": "main", "line": "/permission x"},
		{"agentId": "main", "line": "/permission x", "submittedAttachments": nil},
		{"agentId": "main", "line": "/permission x", "submittedAttachments": []any{"ref"}},
		{"agentId": "main", "line": "/permission x", "submittedAttachments": []any{}, "extra": true},
	} {
		if _, err := s.Tool(t.Context(), "commands/execute", args); err == nil || err.Error() != "dsh/unsupported-operation" {
			t.Fatal("unrestricted command through Tool")
		}
	}
	result, err := s.Tool(t.Context(), "commands/execute", allowed)
	if err != nil || !reflect.DeepEqual(result, reply) || calls.Load() != 1 {
		t.Fatal("settings not compatible with permission action", err)
	}
}

func TestCommandLifetime(t *testing.T) {
	for _, blocked := range []string{"commands/list", "skills/list", "commands/execute"} {
		t.Run(blocked, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			entered, closed := make(chan struct{}), make(chan struct{})
			var calls atomic.Int32
			s, st := commandHost(t, func(r context.Context, method string, _ commandObject) commandObject {
				calls.Add(1)
				if method == blocked {
					close(entered)
					select {
					case <-r.Done():
						close(closed)
					case <-ctx.Done():
					}
					return nil
				}
				if method != "commands/list" {
					t.Error("command continued after cancellation")
				}
				return commandObject{"ok": true, "value": []commandObject{{"name": "plan"}}}
			})
			old := st.chat.key
			scope := s.updateChatScope(st, "main", "snapshot")
			if _, err := s.Commands(ctx, "main", old); !errors.Is(err, errDisconnected) {
				t.Fatal("accepted an old catalog scope")
			}
			if _, err := s.ExecuteCommand(ctx, "other", scope, "/plan"); !errors.Is(err, errDisconnected) {
				t.Fatal("accepted another session")
			}
			canceled, stop := context.WithCancel(ctx)
			stop()
			if _, err := s.ExecuteCommand(canceled, "main", scope, "/plan"); !errors.Is(err, context.Canceled) || calls.Load() != 0 {
				t.Fatal("stale or canceled request reached the Host")
			}
			done := make(chan error, 1)
			go func() {
				if blocked == "skills/list" {
					_, err := s.Commands(ctx, "main", scope)
					done <- err
				} else {
					_, err := s.ExecuteCommand(ctx, "main", scope, "/plan")
					done <- err
				}
			}()
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("missing request")
			}
			switch blocked {
			case "commands/list":
				s.updateChatScope(st, "main", "snapshot")
			case "skills/list":
				s.Unwatch(watchConnection(t, s))
			case "commands/execute":
				if _, err := s.ExecuteCommand(ctx, "main", scope, "/plan"); err == nil || err.Error() != "dsh/command-busy" {
					t.Fatal("accepted a concurrent write")
				}
				s.Disconnect()
			}
			if err := <-done; !errors.Is(err, errDisconnected) {
				t.Fatal("stale command outcome accepted", err)
			}
			select {
			case <-closed:
			case <-ctx.Done():
				t.Fatal("previous target was not canceled")
			}
		})
	}
}

func TestEngineCommands(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	scopes := make(chan string, 1)
	s := New(func(name string, value any) {
		if name == "chat" && value.(dsh.Event).Type == "snapshot" {
			select {
			case scopes <- value.(dsh.Event).Scope:
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	// DSH scans from the nearest Git root, including ancestors of TMPDIR.
	if err := os.Mkdir(filepath.Join(root, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(root, ".agents", "skills", "recipe")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "SKILL.md"), []byte("---\nname: recipe\ndescription: project skill\n---\nFixture.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	id, err := s.Create(ctx, root, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Watch(id, -1, watchConnection(t, s)); err != nil {
		t.Fatal(err)
	}
	var scope string
	select {
	case scope = <-scopes:
	case <-ctx.Done():
		t.Fatal("missing chat scope")
	}
	rows, err := s.Commands(ctx, id, scope)
	if err != nil || !slices.ContainsFunc(rows, func(row dsh.CommandInfo) bool {
		return row.Name == "plan" && row.DefinitionID == "@deepseek-ai/dsh-plan-mode" && !row.Skill && row.TakesInput
	}) {
		t.Fatal("missing plan command", err)
	}
	if !slices.Contains(rows, dsh.CommandInfo{Name: "recipe", Description: "project skill", Skill: true, TakesInput: true}) {
		t.Fatal("missing project skill")
	}
	var previous string
	for _, line := range []string{"/plan", "/plan off"} {
		result, err := s.ExecuteCommand(ctx, id, scope, line)
		if err != nil || result.CommandID == "" || result.CommandID == previous || result.Kind != "success" || result.Text == "" {
			t.Fatal("plan toggle was not acknowledged", err)
		}
		previous = result.CommandID
	}
}
