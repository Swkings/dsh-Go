package dsh_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

// Both clients log in independently to an empty DSH profile. Restarting Dart
// also forces its second read through the persisted session/follow snapshot.
func TestDartInteropEngine(t *testing.T) {
	config := os.Getenv("DSH_DART_PACKAGES")
	if config == "" {
		t.Skip("DSH_DART_PACKAGES unset, Dart client not run")
	}
	base, secret := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	dart := func(id, request string) (string, string) {
		t.Helper()
		params := map[string]string{"base": base, "secret": secret}
		if id != "" {
			params["sessionId"] = id
			params["requestId"] = request
		}
		data, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, "dart", "--packages="+config, "testdata/interop.dart")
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
	id, first := dart("", "")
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
	dart(id, next)
	checkTitle("旧端确认")
}
