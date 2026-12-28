package dsh_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

func dartPackages(t *testing.T) string {
	t.Helper()
	config := os.Getenv("DSH_DART_PACKAGES")
	if config == "" {
		t.Skip("DSH_DART_PACKAGES unset, Dart client not run")
	}
	return config
}

type dartPeer struct {
	config, base, secret string
}

func (p dartPeer) run(t *testing.T, ctx context.Context, params map[string]string) (string, string) {
	t.Helper()
	id := params["sessionId"]
	params["base"], params["secret"] = p.base, p.secret
	data, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "dart", "--packages="+p.config, "testdata/interop.dart")
	cmd.Stdin = bytes.NewReader(data)
	home := t.TempDir()
	cmd.Env = []string{"HOME=" + home, "USERPROFILE=" + home, "PATH=" + os.Getenv("PATH"), "DART_SUPPRESS_ANALYTICS=true", "CI=true"}
	out, err := cmd.Output()
	var got struct{ SessionID, RequestID, Step string }
	if json.Unmarshal(out, &got) != nil || err != nil || got.SessionID == "" {
		t.Fatal("Dart client failed", got.Step, err)
	}
	if id != "" && got.SessionID != id {
		t.Fatal("Dart reopened another session")
	}
	return got.SessionID, got.RequestID
}

// Both clients log in independently to an empty DSH profile. Restarting Dart
// also forces its second read through the persisted session/follow snapshot.
func TestDartInteropEngine(t *testing.T) {
	config := dartPackages(t)
	base, secret := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	peer := dartPeer{config, base, secret}
	id, first := peer.run(t, ctx, map[string]string{})
	if first == "" {
		t.Fatal("Dart sent no request ID")
	}
	c, err := dsh.Login(ctx, base, secret)
	if err != nil {
		t.Fatal("Go login failed")
	}
	defer c.Close()
	checkTitle := func(title string) {
		t.Helper()
		rows, err := c.Sessions(ctx)
		if err != nil || len(rows) != 1 || rows[0].SessionID != id || rows[0].Title != title {
			t.Fatal("missing Dart title", title)
		}
	}
	checkTitle("旧端建会话")
	watch, stop := context.WithCancel(ctx)
	defer stop()
	prompts := make(chan dsh.Message)
	go func() {
		defer close(prompts)
		_ = c.Watch(watch, id, func(e dsh.Event) {
			messages := e.Messages
			if e.Message != nil {
				messages = []dsh.Message{*e.Message}
			}
			for _, m := range messages {
				if m.Role == "user" {
					select {
					case prompts <- m:
					case <-watch.Done():
						return
					}
				}
			}
		})
	}()
	wait := func(requestID string) dsh.Message {
		t.Helper()
		for message := range prompts {
			if message.RequestID == requestID {
				return message
			}
		}
		t.Fatal("missing user message")
		return dsh.Message{}
	}
	old := wait(first)
	if old.Text != "海港 Dart" || len(old.Attachments) != 1 || old.Attachments[0].Name != "来自旧端.txt" || old.Attachments[0].Bytes != 4 {
		t.Fatal("Dart attachment or text changed")
	}
	file, err := c.StagePromptFile(ctx, id, "来自新端.txt", bytes.NewReader([]byte("hello")))
	if err != nil {
		t.Fatal("could not stage Go attachment")
	}
	const next = "f3ad52ca-d030-4fd5-b627-32fc8ab16775"
	if err = c.PromptWithAttachments(ctx, id, "海港 Go", next, nil, []string{file}); err != nil {
		t.Fatal("Go prompt refused")
	}
	wait(next)
	if err = c.Rename(ctx, id, "Go 重新命名"); err != nil {
		t.Fatal("Go rename failed")
	}
	peer.run(t, ctx, map[string]string{"sessionId": id, "requestId": next})
	checkTitle("旧端确认")
}

func startApprovalEngine(t *testing.T) (string, string) {
	t.Helper()
	fixture, err := filepath.Abs("testdata/approval.mjs")
	if err != nil {
		t.Fatal(err)
	}
	patch := filepath.Join(t.TempDir(), "approval.json")
	body, err := json.Marshal([]any{
		map[string]any{"id": "agent-default-model", "config": map[string]string{"provider": "deepseek-official", "model": "deepseek-flash"}},
		map[string]any{"insert": []any{map[string]string{"id": "interop-approval", "name": fixture}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(patch, body, 0600); err != nil {
		t.Fatal(err)
	}
	return testengine.Start(t, "--patch", patch)
}

func TestDartApprovalEngine(t *testing.T) {
	config := dartPackages(t)
	base, secret := startApprovalEngine(t)
	peer := dartPeer{config, base, secret}
	for _, decision := range []string{"rejected", "allowed-once"} {
		t.Run(decision, func(t *testing.T) { peer.approval(t, decision) })
	}
}

func (p dartPeer) approval(t *testing.T, decision string) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	c, err := dsh.Login(ctx, p.base, p.secret)
	if err != nil {
		t.Fatal("login failed")
	}
	defer c.Close()
	id, err := c.Create(ctx, "", "")
	if err != nil {
		t.Fatal("create failed")
	}
	events := make(chan dsh.Event, 16)
	go func() {
		defer close(events)
		_ = c.Watch(ctx, id, func(e dsh.Event) {
			select {
			case events <- e:
			case <-ctx.Done():
			}
		})
	}()
	wait := func(kind string) dsh.Event {
		t.Helper()
		for e := range events {
			if e.Type == kind {
				return e
			}
		}
		t.Fatal("missing", kind)
		return dsh.Event{}
	}
	wait("snapshot")
	if err := c.Prompt(ctx, id, "check", "f3ad52ca-d030-4fd5-b627-32fc8ab16775"); err != nil {
		t.Fatal("prompt failed")
	}
	pending := wait("approval")
	if pending.CallID != "check-1" || pending.ToolName != "interop" || pending.EventID == "" {
		t.Fatal("wrong approval")
	}
	if decision == "allowed-once" {
		if err := c.Respond(ctx, pending.EventID, decision, nil); err != nil {
			t.Fatal("Go reply failed")
		}
		result, err := c.Call(ctx, "session/wait", map[string]any{
			"request": map[string]any{"sessionId": id, "timeoutMs": 15000},
		})
		state, _ := result.(map[string]any)
		if err != nil || state["reason"] != "idle" {
			t.Fatal("turn did not settle")
		}
	}
	p.run(t, ctx, map[string]string{"sessionId": id, "decision": decision})
	if wait("resolved").EventID != pending.EventID {
		t.Fatal("wrong approval retired")
	}
	if err := c.Respond(ctx, pending.EventID, "allowed-once", nil); err == nil || err.Error() != "dsh/request-not-pending" {
		t.Fatal("stale approval remained active")
	}
}
