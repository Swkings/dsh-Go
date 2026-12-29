package desktop

import (
	"cmp"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestAgentPreviewReadOnlyProjection(t *testing.T) {
	type event = map[string]any
	page, err := savedAgentMessages(event{"events": []any{
		event{"type": "user.message", "source": "command-output", "text": "excluded"},
		event{"type": "user.message", "source": "injected", "text": "excluded"},
		event{"type": "user.message", "text": "<dsh-note>excluded</dsh-note>question", "images": []any{"excluded"}},
		event{"type": "assistant.message", "text": "reply<think>excluded</think>"},
		event{"type": "assistant.message", "blocks": []any{event{"type": "text", "text": "pass"}, event{"type": "text", "text": "word=excluded"}}},
		event{"type": "tool.call", "name": "Read", "callId": "excluded", "argsJson": "excluded"},
		event{"type": "tool.result", "text": "excluded"},
		event{"type": "permission.request", "request": event{"id": "excluded"}},
		event{"type": "question.request", "request": event{"id": "excluded"}},
	}})
	want := event{"messages": []map[string]string{
		{"role": "user", "text": "question"}, {"role": "assistant", "text": "reply"},
		{"role": "tool", "text": "Read"}, {"role": "request"}, {"role": "request"},
	}, "hasEarlier": false, "omitted": true}
	if err != nil || !reflect.DeepEqual(page, want) {
		t.Fatal("preview leaked or changed transcript information", err)
	}

	service := &Service{paired: &pairedHost{id: "peer"}}
	_, err = service.Agent(t.Context(), "paired", event{"id": "peer", "op": "preview"})
	if err == nil || err.Error() != "gateway/unsupported-operation" {
		t.Fatal("preview must stay local")
	}
}

// Use the shipped Node AgentHub with an isolated DSH v4 log and no CLI on PATH.
func TestAgentPreviewDSH(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the local Node Agent Host")
	}
	node, err := exec.LookPath(cmp.Or(os.Getenv("DSH_BUNDLED_NODE"), "node"))
	if err != nil || exec.Command(node, "-e", "process.exit(Number(process.versions.node.split('.')[0]) >= 22 ? 0 : 1)").Run() != nil {
		t.Skip("Node.js 22+ unavailable")
	}
	home, s := isolatedComputer(t)
	t.Setenv("DSH_BUNDLED_NODE", node)
	t.Setenv("DSH_GO_NO_HOST_ENV_PROBE", "1")
	dir := filepath.Join(home, ".dsh", "sessions", "project", "saved")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(log string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "session.v4.jsonl"), []byte(log), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const header = `{"id":"saved","createdAt":1}
`
	write(header + `{"type":"turn/start","data":{"turn":1}}
{"type":"user/message","data":{"content":[{"type":"text","text":"old"}]}}
{"type":"turn/end","data":{"turn":1}}
{"type":"turn/start","data":{"turn":2}}
{"type":"user/message","data":{"content":[{"type":"text","text":"你好"}]}}
{"type":"assistant/message","data":{"message":{"content":[{"type":"reasoning","text":"excluded"},{"type":"text","text":"hello"}]}}}
{"type":"turn/end","data":{"turn":2}}
`)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := exec.CommandContext(ctx, node, "../../runtime/agent-host/bin/dsh-go-agents.js", "stop").Run(); err != nil {
			t.Error("stop isolated agent host", err)
		}
	}()
	checkDormant := func() {
		t.Helper()
		_, err := s.Agent(t.Context(), "attach", map[string]any{"key": "acp:dsh/saved"})
		if err == nil || err.Error() != "not-live" {
			t.Fatal("expected a dormant session", err)
		}
	}
	checkDormant()
	args := map[string]any{"backend": "acp:dsh", "sessionId": "saved", "cwd": home, "limit": 2}
	page, err := s.Agent(t.Context(), "preview", args)
	want := []map[string]string{{"role": "user", "text": "你好"}, {"role": "assistant", "text": "hello"}}
	if err != nil || !reflect.DeepEqual(page["messages"], want) || page["hasEarlier"] != true || page["omitted"] != false {
		t.Fatal("unexpected DSH preview", err)
	}
	write(header)
	page, err = s.Agent(t.Context(), "preview", args)
	if err != nil || !reflect.DeepEqual(page["messages"], []map[string]string{}) || page["hasEarlier"] != false {
		t.Fatal("expected an empty preview", err)
	}
	write(header + "{")
	if _, err := s.Agent(t.Context(), "preview", args); err == nil || err.Error() != "agent-preview-unreadable" {
		t.Fatal("corrupt logs must not look empty", err)
	}
	checkDormant()
}
