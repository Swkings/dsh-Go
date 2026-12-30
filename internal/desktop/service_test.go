package desktop

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestLaunchURL(t *testing.T) {
	u, token, err := launchURL("dsh web: https://example.org/dsh/?token=a%2Bb&unused=yes#irrelevant")
	if err != nil || u.String() != "https://example.org/dsh/" || token != "a+b" {
		t.Fatal("failed to separate login from endpoint")
	}
	for _, raw := range []string{"file:///x", "http://name@host/?token=x", "http://host/", "http://%zz/?token=x"} {
		if _, _, err := launchURL(raw); err == nil || err.Error() != "dsh/invalid-login" {
			t.Fatal("malformed URL should return a stable error")
		}
	}
}

func watchConnection(t *testing.T, s *Service) string {
	t.Helper()
	connection, err := s.PromptConnection()
	if err != nil {
		t.Fatal(err)
	}
	return connection
}

func TestDisconnected(t *testing.T) {
	s := New(nil)
	if _, err := s.Sessions(t.Context()); !errors.Is(err, errDisconnected) {
		t.Fatal(err)
	}
	if err := s.Watch("one", -1, ""); !errors.Is(err, errDisconnected) {
		t.Fatal(err)
	}
	if _, err := s.Tool(t.Context(), "session/prompt", nil); err == nil {
		t.Fatal("unrestricted RPC")
	}
	if err := s.Subscribe("s", "$events", nil); err == nil {
		t.Fatal("unrestricted subscription")
	}
	if err := s.TerminalInput(t.Context(), "s", nil); err == nil {
		t.Fatal("stale attachment")
	}
	s.Disconnect()
}

func TestEngineWorkspace(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	events := make(chan map[string]any, 64)
	s := New(func(name string, v any) {
		if strings.HasPrefix(name, "tool:") {
			select {
			case events <- v.(map[string]any):
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Connect(ctx, "invalid"); err == nil {
		t.Fatal("invalid connection succeeded")
	}
	call := func(method string, args map[string]any) any {
		t.Helper()
		value, err := s.Tool(ctx, method, args)
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		return value
	}
	next := func() map[string]any {
		t.Helper()
		select {
		case event := <-events:
			if event["error"] != nil {
				t.Fatal(event["error"])
			}
			return event["value"].(map[string]any)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
			return nil
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sample.txt"), []byte("first\nsecond"), 0600); err != nil {
		t.Fatal(err)
	}
	req := func(fields map[string]any) map[string]any { return map[string]any{"request": fields} }
	view := call("workspace/create", req(map[string]any{"path": dir})).(map[string]any)
	workspace := view["workspace"].(map[string]any)["workspaceId"].(string)
	id, err := s.Create(ctx, "", workspace)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Subscribe("work", "workspace/follow", nil); err != nil {
		t.Fatal(err)
	}
	if next()["type"] != "baseline" {
		t.Fatal("missing workspace baseline")
	}
	s.Unsubscribe("work")
	files := call("workspaceFiles/list", map[string]any{"workspaceFileScopeId": id, "path": "."}).(map[string]any)
	if len(files["entries"].([]any)) != 1 {
		t.Fatal("unexpected directory")
	}
	text := call("workspaceFiles/read", map[string]any{"workspaceFileScopeId": id, "path": "sample.txt", "range": map[string]any{"offset": 1, "limit": 50}}).(map[string]any)
	if text["text"] != "first\nsecond" {
		t.Fatal("wrong file contents")
	}
	target := filepath.Join(t.TempDir(), "download")
	client, _ := s.active()
	if ok, err := saveDownload(ctx, client, id, "sample.txt", target); !ok || err != nil {
		t.Fatal("download failed", err)
	}
	if _, err := saveDownload(ctx, client, id, "missing.txt", target); err == nil {
		t.Fatal("download of missing file succeeded")
	}
	if content, err := os.ReadFile(target); err != nil || string(content) != "first\nsecond" {
		t.Fatal("download damaged by failed replacement")
	}
	for _, method := range []string{"models/catalog", "permissionPresets/catalog", "schedule/catalog", "pluginManager/listPlugins", "pluginManager/listBundles", "agentPresets/list", "llm/listConfigurableProviders"} {
		call(method, nil)
	}
	if _, err := s.Credential(ctx, "", ""); err != nil {
		t.Fatal(err)
	}
	call("skills/list", req(map[string]any{"sessionId": id}))
	call("terminal/list", map[string]any{"sessionId": id})
	call("workspace/rename", req(map[string]any{"workspaceId": workspace, "title": "Workspace test"}))
	call("workspace/delete", req(map[string]any{"workspaceId": workspace}))
	s.Disconnect()
	if _, err := s.Sessions(ctx); !errors.Is(err, errDisconnected) {
		t.Fatal("retained old connection")
	}
}

// Exercise the real PTY, not just the terminal list or the local input queue.
func TestEngineTerminal(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	frames := make(chan map[string]any, 32)
	s := New(func(name string, v any) {
		select {
		case frames <- v.(map[string]any):
		case <-ctx.Done():
		}
	})
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal(err)
	}
	id, err := s.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	const terminal = "dsh-go-test"
	args := map[string]any{"agentId": id, "id": terminal}
	env, err := s.Tool(ctx, "terminal/environment", map[string]any{"agentId": id})
	if err != nil || env.(map[string]any)["maxInputBytes"] == nil {
		t.Fatal("missing terminal limits", err)
	}
	shells, err := s.Tool(ctx, "terminal/shells", map[string]any{"agentId": id})
	if err != nil || len(shells.([]any)) == 0 {
		t.Fatal("missing shell list", err)
	}
	shell := shells.([]any)[0].(map[string]any)["path"]
	_, err = s.Tool(ctx, "terminal/create", map[string]any{"agentId": id, "request": map[string]any{
		"id": terminal, "cols": 80, "rows": 24, "shellPath": shell,
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := s.Tool(ctx, "terminal/close", args); err != nil {
			t.Error(err)
		}
	}()
	if err := s.Subscribe("pty", "terminal/attach", args); err != nil {
		t.Fatal(err)
	}
	defer s.Unsubscribe("pty")
	var output strings.Builder
	ack := false
	for !ack || !strings.Contains(output.String(), "go-reply") {
		select {
		case frame := <-frames:
			if frame["done"] == true {
				t.Fatal("attachment ended", frame["error"])
			}
			event := frame["value"].(map[string]any)
			switch event["type"] {
			case "snapshot":
				if event["writable"] != true {
					t.Fatal("read-only terminal")
				}
				if err := s.TerminalInput(ctx, "pty", map[string]any{"type": "write", "sequence": 1, "data": "printf '%s%s\\n' 'go-' 'reply'\r"}); err != nil {
					t.Fatal(err)
				}
			case "output":
				output.WriteString(event["data"].(string))
			case "ack":
				ack = event["sequence"] == float64(1) && event["refusal"] == nil
			}
		case <-ctx.Done():
			t.Fatal("missing terminal output or ack")
		}
	}
}
