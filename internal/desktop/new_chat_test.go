package desktop

import (
	"context"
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

func TestNewChatEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	s := New(nil)
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal("isolated connection failed")
	}
	client, connection, err := s.clientConnection()
	if err != nil {
		t.Fatal(err)
	}
	type row = map[string]any
	dir := t.TempDir()
	view, err := client.Call(ctx, "workspace/create", row{"request": row{"path": dir}})
	if err != nil {
		t.Fatal("workspace creation failed")
	}
	workspace := view.(row)["workspace"].(row)["workspaceId"].(string)
	if id, err := s.CreateWithPreset(ctx, connection, dir, workspace, "minimal"); id != "" || !errors.Is(err, errChatOption) {
		t.Fatal("accepted ambiguous target")
	}
	id, err := s.CreateWithPreset(ctx, connection, "", workspace, "minimal")
	if err != nil || id == "" {
		t.Fatal("preset was not confirmed", err)
	}
	if err = s.ApplyChatOption(ctx, connection, id, ChatSetup{Permission: "workspace-write"}); err != nil {
		t.Fatal("permission was not accepted", err)
	}
	if err = s.ApplyChatOption(ctx, connection, id, ChatSetup{Permission: "not-a-preset"}); !errors.Is(err, errChatPermission) {
		t.Fatal("accepted the Host's command error")
	}
	sessions, err := client.Sessions(ctx)
	if err != nil {
		t.Fatal("could not read workspace directory")
	}
	found := false
	for _, session := range sessions {
		if session.SessionID == id && session.Cwd == dir {
			found = true
		}
	}
	if !found {
		t.Fatal("session missing from chosen directory")
	}
	raw, err := client.Call(ctx, "session/projections", row{"request": row{"sessionId": id}})
	if err != nil {
		t.Fatal("could not read host projections")
	}
	values := raw.(row)["values"].(row)
	if values["agentPreset"] != "minimal" || values["permissions"].(row)["currentValue"] != "workspace-write" {
		t.Fatal("created session did not retain the chosen preset and permission")
	}
}

func TestNewChatCreation(t *testing.T) {
	type row = commandObject
	for _, tc := range []struct {
		name, preset string
		reply        row
		want         error
	}{
		{"host default", "", row{"sessionId": "one"}, nil},
		{"confirmed", "minimal", row{"sessionId": "one", "agentPreset": "minimal"}, nil},
		{"ignored", "minimal", row{"sessionId": "one"}, dsh.ErrChatPresetUnconfirmed},
		{"changed", "minimal", row{"sessionId": "one", "agentPreset": "standard"}, dsh.ErrChatPresetUnconfirmed},
		{"missing id", "minimal", row{"agentPreset": "minimal"}, errChatCreate},
		{"lost", "minimal", nil, errChatCreate},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			s, _ := commandHost(t, func(_ context.Context, method string, args row) row {
				if method == "agentPresets/list" && tc.preset == "" {
					return row{"ok": true, "value": row{"presets": []row{{"id": "standard", "isDefault": true}}}}
				}
				request := row{"cwd": "workspace"}
				if tc.preset != "" {
					request["agentPreset"] = tc.preset
				}
				if method != "session/create" || !reflect.DeepEqual(args, row{"request": request}) || calls.Add(1) != 1 {
					t.Error("wrong or repeated create request")
				}
				if tc.reply == nil {
					return nil
				}
				return row{"ok": true, "value": tc.reply}
			})
			connection, _ := s.PromptConnection()
			s.Unwatch(connection)
			id, err := s.CreateWithPreset(t.Context(), connection, "workspace", "", tc.preset)
			wantID := ""
			if tc.want == nil {
				wantID = "one"
			}
			if !errors.Is(err, tc.want) || calls.Load() != 1 || id != wantID {
				t.Fatal("incorrect session creation outcome")
			}
		})
	}
}

func TestNewChatDefault(t *testing.T) {
	type row = commandObject
	minimal := row{"id": "minimal"}
	for _, tc := range []struct {
		name    string
		presets []row
		want    string
	}{
		{"visible", []row{minimal, {"id": "standard", "isDefault": true}}, ""},
		{"internal", []row{{"id": "dsh-go-diagnostics", "isDefault": true}, minimal}, "minimal"},
		{"broken", []row{{"id": "missing", "broken": "unavailable", "isDefault": true}, minimal}, "minimal"},
		{"removed", []row{minimal}, "minimal"},
		{"old host", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := commandHost(t, func(_ context.Context, method string, args row) row {
				if method == "agentPresets/list" {
					if tc.presets == nil {
						return row{"ok": false, "error": row{"code": "rpc/method-not-found"}}
					}
					return row{"ok": true, "value": row{"presets": tc.presets}}
				}
				request := row{}
				if tc.want != "" {
					request["agentPreset"] = tc.want
				}
				if method != "session/create" || !reflect.DeepEqual(args, row{"request": request}) {
					t.Error("unexpected default for ordinary chat")
				}
				return row{"ok": true, "value": row{"sessionId": "one", "agentPreset": tc.want}}
			})
			if id, err := s.Create(t.Context(), "", ""); err != nil || id != "one" {
				t.Fatal("could not create ordinary chat", err)
			}
		})
	}
}

func TestNewChatModel(t *testing.T) {
	type row = commandObject
	for _, tc := range []struct {
		name, effort string
		selected     row
		want         error
	}{
		{"confirmed", "high", row{"provider": "test", "model": "m", "reasoningEffort": "high"}, nil},
		{"optional effort", "", row{"provider": "test", "model": "m"}, nil},
		{"no selection", "", nil, errChatModel},
		{"wrong provider", "", row{"provider": "other", "model": "m"}, errChatModel},
		{"wrong model", "", row{"provider": "test", "model": "M"}, errChatModel},
		{"wrong effort", "high", row{"provider": "test", "model": "m", "reasoningEffort": "low"}, errChatModel},
		{"rejected", "", nil, errChatModel},
		{"lost", "", nil, errChatModel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			s, _ := commandHost(t, func(_ context.Context, method string, args row) row {
				request := row{"sessionId": "one", "provider": "test", "model": "m"}
				if tc.effort != "" {
					request["reasoningEffort"] = tc.effort
				}
				if method != "session/selectModel" || !reflect.DeepEqual(args, row{"request": request}) || calls.Add(1) != 1 {
					t.Error("wrong or repeated model request")
				}
				switch tc.name {
				case "lost":
					return nil
				case "rejected":
					return row{"ok": false, "error": row{"code": "session/model-unavailable", "message": "private provider diagnostics"}}
				}
				return row{"ok": true, "value": row{"selected": tc.selected, "defaultSave": row{"status": "failed"}}}
			})
			connection, _ := s.PromptConnection()
			s.Unwatch(connection)
			option := ChatSetup{Provider: "test", Model: "m", ReasoningEffort: tc.effort}
			if err := s.ApplyChatOption(t.Context(), connection, "one", option); !errors.Is(err, tc.want) || calls.Load() != 1 {
				t.Fatal("incorrect model selection outcome")
			}
		})
	}
}

func TestNewChatInvalid(t *testing.T) {
	s, _ := commandHost(t, func(context.Context, string, commandObject) commandObject {
		t.Error("invalid option reached the Host")
		return nil
	})
	conn, _ := s.PromptConnection()
	for _, preset := range []string{"dsh-go-diagnostics", "dsh-go-companion-full", " standard", "standard\nother"} {
		if id, err := s.CreateWithPreset(t.Context(), conn, "", "", preset); id != "" || !errors.Is(err, errChatOption) {
			t.Fatal("invalid preset accepted")
		}
	}
	for _, option := range []ChatSetup{
		{}, {Preset: "minimal"}, {Provider: "p"}, {Model: "m"}, {ReasoningEffort: "high"},
		{Permission: "workspace-write", Preset: "standard"}, {Permission: "workspace-write", Provider: "p", Model: "m"},
		{Permission: "workspace-write", ReasoningEffort: "high"}, {Permission: "x\n/plan"}, {Permission: "x\u2028/plan"},
		{Permission: " "}, {Provider: "p", Model: " "}, {Provider: "p", Model: "m", ReasoningEffort: "high\r/plan"},
	} {
		if err := s.ApplyChatOption(t.Context(), conn, "one", option); !errors.Is(err, errChatOption) {
			t.Fatal("empty, mixed or malformed setup accepted")
		}
	}
	if err := s.ApplyChatOption(t.Context(), conn, "", ChatSetup{Permission: "workspace-write"}); !errors.Is(err, errChatOption) {
		t.Fatal("missing session accepted")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.CreateWithPreset(canceled, conn, "", "", ""); !errors.Is(err, context.Canceled) {
		t.Fatal("accepted canceled creation")
	}
	if err := s.ApplyChatOption(canceled, conn, "one", ChatSetup{Permission: "workspace-write"}); !errors.Is(err, context.Canceled) {
		t.Fatal("accepted canceled permission change")
	}
}

func TestNewChatSwitch(t *testing.T) {
	for _, method := range []string{"session/create", "commands/execute", "session/selectModel"} {
		t.Run(method, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			entered := make(chan struct{}, 1)
			s, _ := commandHost(t, func(requestCtx context.Context, got string, args commandObject) commandObject {
				if got != method {
					t.Error("unexpected method")
				}
				if got == "commands/execute" && !reflect.DeepEqual(args, commandObject{
					"agentId": "one", "line": "/permission workspace-write", "submittedAttachments": []any{},
				}) {
					t.Error("unexpected permission request")
				}
				entered <- struct{}{}
				select {
				case <-requestCtx.Done():
				case <-ctx.Done():
				}
				return nil
			})
			old, _ := s.PromptConnection()
			apply := func() error {
				switch method {
				case "session/create":
					_, err := s.CreateWithPreset(ctx, old, "", "", "minimal")
					return err
				case "commands/execute":
					return s.ApplyChatOption(ctx, old, "one", ChatSetup{Permission: "workspace-write"})
				default:
					return s.ApplyChatOption(ctx, old, "one", ChatSetup{Provider: "test", Model: "m"})
				}
			}
			done := make(chan error, 1)
			go func() { done <- apply() }()
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("first Host never received request")
			}
			promptHost(t, s, func(http.ResponseWriter, *http.Request) { t.Error("option reached another Host") })
			if !errors.Is(<-done, errDisconnected) || !errors.Is(apply(), errDisconnected) {
				t.Fatal("accepted a stale setup")
			}
		})
	}
}
