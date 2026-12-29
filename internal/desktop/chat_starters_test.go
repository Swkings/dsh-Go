package desktop

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestChatStartersStreamEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	frames := make(chan string, 8)
	s := New(func(name string, value any) {
		if name == "tool:welcome" {
			b, _ := json.Marshal(value)
			select {
			case frames <- string(b):
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal("cannot connect to isolated engine")
	}
	generation, err := s.PromptConnection()
	if err != nil || generation == "" {
		t.Fatal("missing Host generation")
	}
	wait := func(want string) {
		t.Helper()
		select {
		case got := <-frames:
			if got != want {
				t.Fatal("unexpected new-chat frame")
			}
		case <-ctx.Done():
			t.Fatal("missing new-chat frame")
		}
	}
	attach := func(connection string) {
		t.Helper()
		if err := s.Subscribe("welcome", "chatStarters", map[string]any{"connection": connection, "sessionId": "forged", "path": "/not-user-supplied"}); err != nil {
			t.Fatal("could not attach")
		}
	}
	attach("stale")
	wait(`{"done":true,"error":"` + errDisconnected.Error() + `"}`)
	attach(generation)
	defer s.Unsubscribe("welcome")
	rows, err := s.Sessions(ctx)
	if err != nil || len(rows) != 0 {
		t.Fatal("subscription created a session")
	}

	fixture := func(prompt string) string {
		t.Helper()
		root := t.TempDir()
		home := filepath.Join(root, ".dsh")
		skill := filepath.Join(home, "skills", "dsh-go-ui", "SKILL.md")
		file := filepath.Join(home, "dsh-go", "ui.json")
		for _, dir := range []string{filepath.Join(root, ".git"), filepath.Dir(skill), filepath.Dir(file)} {
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(skill, []byte("---\nname: dsh-go-ui\ndescription: UI fixture\n---\nExample only.\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(starterFile(prompt)), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Create(ctx, root, ""); err != nil {
			t.Fatal("cannot create test fixture")
		}
		if _, err := s.Sessions(ctx); err != nil {
			t.Fatal("cannot refresh session list")
		}
		return file
	}
	frame := func(text string) string {
		return `{"value":[{"title":"Start","subtitle":"Hint","text":"` + text + `"}]}`
	}
	first := fixture("first")
	wait(frame("first"))
	if err := os.WriteFile(first, []byte(starterFile("edited")), 0600); err != nil {
		t.Fatal(err)
	}
	wait(frame("edited"))
	second := fixture("second")
	wait(`{"value":[]}`)
	wait(frame("second"))
	if err := os.WriteFile(first, []byte(starterFile("obsolete")), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(second); err != nil {
		t.Fatal(err)
	}
	wait(`{"value":[]}`)
}

func starterFile(prompt string) string {
	return `{"version":1,"hide":["turnFooter"],"composer":{"quickActions":[{"label":"other","action":{"type":"send","text":"not here"}}]},"emptyState":{"suggestions":[
		{"title":"link","action":{"type":"link","url":"https://example.invalid"}},
		{"title":"Start","subtitle":"Hint","action":{"type":"send","text":"` + prompt + `","name":"private"}}
	]}}`
}
