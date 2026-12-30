package desktop

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

// The pre-step fixture holds a real turn before model or tool execution.
func approvalEngine(t *testing.T) (string, string) {
	t.Helper()
	fixture, err := filepath.Abs("../dsh/testdata/approval.mjs")
	if err != nil {
		t.Fatal(err)
	}
	patch := filepath.Join(t.TempDir(), "stop.yml")
	config := fmt.Sprintf(`- id: agent-default-model
  config: {provider: deepseek-official, model: deepseek-flash}
- insert:
    - id: interop-approval
      name: %q
`, fixture)
	if err := os.WriteFile(patch, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	return testengine.Start(t, "--patch", patch)
}

// Stopping must dismiss the pending prompt without any approval response.
func TestCancelTurnEngine(t *testing.T) {
	base, secret := approvalEngine(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	events := make(chan dsh.Event, 32)
	s := New(func(name string, value any) {
		if name == "chat" {
			select {
			case events <- value.(dsh.Event):
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	defer cancel()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(secret)); err != nil {
		t.Fatal("isolated Host login failed")
	}
	id, err := s.Create(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Watch(id, -1, watchConnection(t, s)); err != nil {
		t.Fatal(err)
	}
	var scope, prompt string
	var running, sent, resolved bool
	for !sent || running || !resolved {
		select {
		case <-ctx.Done():
			t.Fatalf("stop not observed (running=%t, sent=%t, resolved=%t)", running, sent, resolved)
		case e := <-events:
			switch e.Type {
			case "snapshot":
				if scope != "" {
					t.Fatal("unexpected reconnect")
				}
				scope = e.Scope
				if err := s.Send(ctx, id, "test", rand.Text(), nil); err != nil {
					t.Fatal(err)
				}
			case "approval":
				prompt = e.EventID
			case "status":
				running = e.Running
			case "resolved":
				resolved = prompt != "" && e.EventID == prompt
			}
			if !sent && running && prompt != "" {
				if err := s.CancelTurn(ctx, id, scope); err != nil {
					t.Fatal(err)
				}
				sent = true
			}
		}
	}
}
