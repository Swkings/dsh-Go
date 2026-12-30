package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestNewChatFallbackEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	s := New(nil)
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal("isolated connection failed")
	}
	conn, err := s.PromptConnection()
	if err != nil {
		t.Fatal(err)
	}
	before, err := s.Sessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	got, err := s.CreateNewChat(ctx, conn, dir, "ws-gone", "ops-ptc")
	if err != nil || got.SessionID == "" || !got.WorkspaceFallback || got.UsedPreset == "" || got.MissingPreset != "ops-ptc" {
		t.Fatal("combined fallback failed", err)
	}
	rows, err := s.Sessions(ctx)
	if err != nil || len(rows) != len(before)+1 {
		t.Fatal("expected exactly one new session")
	}
	for _, row := range rows {
		if row.SessionID != got.SessionID {
			continue
		}
		if row.Cwd != dir {
			t.Fatal("fallback directory changed")
		}
		raw, err := s.Tool(ctx, "agentPresets/list", nil)
		if err != nil || raw == nil || dsh.InternalPreset(got.UsedPreset) {
			t.Fatal("unavailable replacement")
		}
		c := s.clientForConnection(conn)
		value, err := c.Call(ctx, "session/projections", commandObject{"request": commandObject{"sessionId": got.SessionID}})
		if err != nil || value.(commandObject)["values"].(commandObject)["agentPreset"] != got.UsedPreset {
			t.Fatal("replacement did not match Host state")
		}
		return
	}
	t.Fatal("missing created session")
}

// app/test/workspace/workspaces_state_test.dart and support.dart exercise
// ws-gone, ops-ptc and no-default. The Go client additionally requires the
// selected preset to be acknowledged by an explicit create response.
func TestNewChatFallback(t *testing.T) {
	type row = commandObject
	success := func(value row) row { return row{"ok": true, "value": value} }
	denied := func(code string, details row) row {
		return row{"ok": false, "error": row{"code": code, "message": "private diagnostics", "details": details}}
	}
	missing := denied("agent-preset/not-found", row{"agentPreset": "ops-ptc", "available": []string{"untrusted"}})
	gone := denied("workspace/not-found", row{"workspaceId": "ws-gone"})
	offer := func(items ...row) row { return success(row{"presets": items}) }
	standard := row{"id": "standard", "name": "Standard"}
	minimal := row{"id": "minimal", "isDefault": true}
	hidden := row{"id": "dsh-go-companion-full", "isDefault": true}
	broken := row{"id": "broken", "broken": "missing plugin"}
	catalog := offer(hidden, broken, standard, row{"id": "minimal"})
	const dir = "/root/workspace"
	stale := row{"cwd": dir, "agentPreset": "ops-ptc"}
	original := row{"cwd": dir}
	replaced := row{"cwd": dir, "agentPreset": "standard"}
	workspace := row{"workspaceId": "ws-gone", "agentPreset": "ops-ptc"}
	confirmed := success(row{"sessionId": "new", "agentPreset": "standard"})
	used := dsh.NewChatResult{SessionID: "new", MissingPreset: "ops-ptc", UsedPreset: "standard", UsedPresetName: "Standard"}
	both := used
	both.WorkspaceFallback = true
	type step struct{ request, reply row }
	for _, tc := range []struct {
		name, preset, space string
		calls               []step
		want                dsh.NewChatResult
		fail                error
	}{
		{"stale default", "", "", []step{{nil, offer(row{"id": "ops-ptc", "isDefault": true})}, {original, missing}, {nil, catalog}, {replaced, confirmed}}, used, nil},
		{"no default", "", "", []step{{nil, offer(row{"id": "standard", "isDefault": true})}, {original, denied("agent-preset/no-default", nil)}, {nil, catalog}, {replaced, confirmed}}, dsh.NewChatResult{SessionID: "new", UsedPreset: "standard", UsedPresetName: "Standard"}, nil},
		{"workspace removed", "ops-ptc", "ws-gone", []step{{workspace, gone}, {stale, success(row{"sessionId": "new", "agentPreset": "ops-ptc"})}}, dsh.NewChatResult{SessionID: "new", WorkspaceFallback: true}, nil},
		{"workspace first", "ops-ptc", "ws-gone", []step{{workspace, gone}, {stale, missing}, {nil, catalog}, {replaced, confirmed}}, both, nil},
		{"preset first", "ops-ptc", "ws-gone", []step{{workspace, missing}, {nil, catalog}, {row{"workspaceId": "ws-gone", "agentPreset": "standard"}, gone}, {replaced, confirmed}}, both, nil},
		{"visible default", "ops-ptc", "", []step{{stale, missing}, {nil, offer(standard, minimal)}, {row{"cwd": dir, "agentPreset": "minimal"}, success(row{"sessionId": "new", "agentPreset": "minimal"})}}, dsh.NewChatResult{SessionID: "new", MissingPreset: "ops-ptc", UsedPreset: "minimal"}, nil},
		{"no offered preset", "ops-ptc", "", []step{{stale, missing}, {nil, offer(hidden, broken, row{"id": "dsh-go-diagnostics"})}}, dsh.NewChatResult{}, errChatCreate},
		{"same preset", "ops-ptc", "", []step{{stale, missing}, {nil, offer(row{"id": "ops-ptc"}, standard)}}, dsh.NewChatResult{}, errChatCreate},
		{"second denial", "ops-ptc", "", []step{{stale, missing}, {nil, catalog}, {replaced, missing}}, dsh.NewChatResult{}, errChatCreate},
		{"catalog unavailable", "ops-ptc", "", []step{{stale, missing}, {nil, nil}}, dsh.NewChatResult{}, errChatCreate},
		{"network lost", "ops-ptc", "", []step{{stale, nil}}, dsh.NewChatResult{}, errChatCreate},
		{"missing receipt", "ops-ptc", "", []step{{stale, success(row{"sessionId": "new"})}}, dsh.NewChatResult{}, dsh.ErrChatPresetUnconfirmed},
		{"wrong replacement", "ops-ptc", "", []step{{stale, missing}, {nil, catalog}, {replaced, success(row{"sessionId": "new", "agentPreset": "other"})}}, dsh.NewChatResult{}, dsh.ErrChatPresetUnconfirmed},
		{"missing ID", "ops-ptc", "", []step{{stale, success(row{"agentPreset": "ops-ptc"})}}, dsh.NewChatResult{}, errChatCreate},
		{"post-create failure", "ops-ptc", "ws-gone", []step{{workspace, denied("session/workspace-attach-failed", row{"sessionId": "one"})}}, dsh.NewChatResult{}, errChatCreate},
		{"conflicting receipt", "ops-ptc", "ws-gone", []step{{workspace, denied("workspace/not-found", row{"sessionId": "one"})}}, dsh.NewChatResult{}, errChatCreate},
		{"wrong workspace", "ops-ptc", "ws-gone", []step{{workspace, denied("workspace/not-found", row{"workspaceId": "different"})}}, dsh.NewChatResult{}, errChatCreate},
		{"workspace already omitted", "ops-ptc", "", []step{{stale, gone}}, dsh.NewChatResult{}, errChatCreate},
		{"forbidden", "ops-ptc", "ws-gone", []step{{workspace, denied("gateway/forbidden", nil)}}, dsh.NewChatResult{}, errChatCreate},
		{"dedicated", "dsh-go-diagnostics", "", nil, dsh.NewChatResult{}, errChatOption},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			s, _ := commandHost(t, func(_ context.Context, method string, args row) row {
				i := int(calls.Add(1)) - 1
				if i >= len(tc.calls) {
					t.Error("unexpected retry")
					return nil
				}
				step := tc.calls[i]
				if step.request == nil {
					if method != "agentPresets/list" || len(args) != 0 {
						t.Error("expected catalog read")
					}
				} else if method != "session/create" || !reflect.DeepEqual(args, row{"request": step.request}) {
					t.Error("wrong create payload")
				}
				return step.reply
			})
			conn, _ := s.PromptConnection()
			got, err := s.CreateNewChat(t.Context(), conn, dir, tc.space, tc.preset)
			if got != tc.want || !errors.Is(err, tc.fail) || int(calls.Load()) != len(tc.calls) {
				t.Fatal("incorrect fallback result or repeated call", err)
			}
		})
	}
}

func TestNewChatFallbackUncorrelated(t *testing.T) {
	s := New(nil)
	defer s.ServiceShutdown()
	var calls atomic.Int32
	promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/api/session/create" {
			t.Error("unexpected call")
		}
		json.NewEncoder(w).Encode(commandObject{"type": "server-response", "rpcId": "other", "result": commandObject{"ok": false, "error": commandObject{"code": "workspace/not-found"}}})
	})
	conn, _ := s.PromptConnection()
	_, err := s.CreateNewChat(t.Context(), conn, "folder", "gone", "minimal")
	if !errors.Is(err, errChatCreate) || calls.Load() != 1 {
		t.Fatal("mismatched acknowledgement retried")
	}
}

func TestNewChatFallbackSwitch(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	entered := make(chan struct{})
	var writes atomic.Int32
	s, _ := commandHost(t, func(request context.Context, method string, _ commandObject) commandObject {
		if method == "agentPresets/list" {
			close(entered)
			select {
			case <-request.Done():
			case <-ctx.Done():
			}
			return commandObject{"ok": true, "value": commandObject{"presets": []commandObject{{"id": "standard"}}}}
		}
		writes.Add(1)
		return commandObject{"ok": false, "error": commandObject{"code": "agent-preset/not-found"}}
	})
	conn, _ := s.PromptConnection()
	done := make(chan error, 1)
	go func() { _, err := s.CreateNewChat(ctx, conn, "folder", "", "ops-ptc"); done <- err }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("no registry read")
	}
	s.Disconnect()
	select {
	case err := <-done:
		if !errors.Is(err, errDisconnected) || writes.Load() != 1 {
			t.Fatal("retried on retired Host")
		}
	case <-ctx.Done():
		t.Fatal("stale registry read not canceled")
	}
}
