package desktop

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestChatUIStreamEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	scope := make(chan string, 2)
	replies := make(chan map[string]any, 8)
	s := New(func(name string, value any) {
		switch name {
		case "chat":
			event := value.(dsh.Event)
			if event.Type == "snapshot" {
				select {
				case scope <- event.Scope:
				case <-ctx.Done():
				}
			}
		case "tool:ui":
			select {
			case replies <- value.(map[string]any):
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal("cannot connect to isolated engine")
	}
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, ".dsh")
	skill := filepath.Join(home, "skills", "dsh-go-ui")
	if err := os.MkdirAll(skill, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\nname: dsh-go-ui\ndescription: UI fixture\n---\nExample only.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(home, "dsh-go", "ui.json")
	if err := os.MkdirAll(filepath.Dir(source), 0700); err != nil {
		t.Fatal(err)
	}
	data := "{\"version\":1," + strings.Repeat("\n", 5001) + "\"hide\":[\"turnFooter\"],\"other\":\"private fixture\"}"
	if err := os.WriteFile(source, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	id, err := s.Create(ctx, root, "")
	if err != nil || s.Watch(id, -1, watchConnection(t, s)) != nil {
		t.Fatal("cannot watch fixture conversation")
	}
	var key string
	select {
	case key = <-scope:
	case <-ctx.Done():
		t.Fatal("missing chat scope")
	}
	frame := func() map[string]any {
		t.Helper()
		select {
		case item := <-replies:
			return item
		case <-ctx.Done():
			t.Fatal("missing subscription frame")
		}
		return nil
	}
	request := func(session, scope string) map[string]any {
		t.Helper()
		if err := s.Subscribe("ui", "chatUI", map[string]any{"sessionId": session, "scope": scope, "path": "/not-client-supplied"}); err != nil {
			t.Fatal("cannot attach")
		}
		return frame()
	}
	stale := func(session, scope string) {
		t.Helper()
		if got := request(session, scope); got["done"] != true || got["error"] != errDisconnected.Error() || got["value"] != nil {
			t.Fatal("incorrect conversation or generation was accepted")
		}
	}
	stale(id, "old")
	stale("another", key)
	raw, _ := json.Marshal(request(id, key))
	if string(raw) != "{\"value\":{\"turnFooter\":true,\"tokenCount\":false}}" {
		t.Fatal("unexpected settings projection")
	}
	for _, text := range []string{"first", "updated"} {
		body := `{"version":1,"hide":["turnFooter"],"composer":{"quickActions":[
			{"label":"other","action":{"type":"command","name":"plan"}},
			{"label":"Quick","action":{"type":"send","text":"` + text + `","url":"https://example.invalid"}}
		]}}`
		if err := os.WriteFile(source, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		wire, _ := json.Marshal(frame())
		if string(wire) != `{"value":{"quickActions":[{"label":"Quick","text":"`+text+`"}],"turnFooter":true,"tokenCount":false}}` {
			t.Fatal("unexpected quick text or unrelated data in chat subscription")
		}
	}
	s.Unwatch(watchConnection(t, s))
	if frame()["done"] != true {
		t.Fatal("unwatch did not stop the file observer")
	}
	stale(id, key)
}
