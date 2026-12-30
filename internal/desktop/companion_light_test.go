package desktop

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Swkings/dsh-Go/internal/companionlight"
)

func TestCompanionLight(t *testing.T) {
	ctx := t.Context()
	key := rand.Text()
	entered := make(chan struct{})
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("unexpected model request")
			http.Error(w, "bad", 400)
			return
		}
		var body struct {
			Messages []struct{ Role, Content string }
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Messages) < 2 || body.Messages[0].Role != "system" {
			t.Error("missing chat context")
			http.Error(w, "bad", 400)
			return
		}
		n := len(body.Messages)
		switch body.Messages[n-1].Content {
		case "wait":
			close(entered)
			<-r.Context().Done()
			return
		case "first":
			if n != 2 {
				t.Error("unexpected prior history")
			}
		case "second":
			if n != 4 || body.Messages[1].Content != "first" || body.Messages[2].Content != "reply" {
				t.Error("missing previous exchange")
			}
		default:
			t.Error("unexpected message")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"content":"rep"}}]}

data: {"choices":[{"index":0,"delta":{"content":"ly"},"finish_reason":"stop"}]}

data: [DONE]

`)
	}))
	defer host.Close()
	store := &memoryStore{}
	var reply strings.Builder
	s := NewWithPlatform(func(name string, value any) {
		payload := value.(map[string]string)
		if name != "companion:light" || payload["id"] != "request" {
			t.Error("misrouted light reply")
		}
		reply.WriteString(payload["delta"])
	}, nil, Platform{CompanionLight: store})
	defer s.ServiceShutdown()
	var revision string
	call := func(op string, args map[string]any) map[string]any {
		t.Helper()
		if args != nil {
			args["revision"] = revision
		}
		v, err := s.Companion(ctx, op, args)
		if err != nil {
			t.Fatal(op, err)
		}
		b, _ := json.Marshal(v)
		if strings.Contains(string(b), key) {
			t.Fatal("credential leaked in reply")
		}
		page := v.(map[string]any)
		revision = page["revision"].(string)
		return page
	}
	state := call("lightLoad", nil)
	if state["hasKey"] != false || state["model"] != companionlight.DeepSeekModel {
		t.Fatal("expected unconfigured default")
	}
	call("lightDraft", map[string]any{"draft": "first"})
	saved := revision
	if _, err := s.Companion(ctx, "lightSend", map[string]any{"revision": revision, "id": "request", "draft": "first"}); !errors.Is(err, companionlight.ErrNoKey) {
		t.Fatal("unconfigured send", err)
	}
	if state := call("lightLoad", nil); state["draft"] != "first" || revision != saved {
		t.Fatal("draft lost")
	}
	settings := map[string]any{"api": companionlight.OpenAICompletions, "model": "local", "baseURL": host.URL + "/v1", "apiKey": key}
	call("lightConfigure", settings)
	if _, err := s.Companion(ctx, "lightClear", map[string]any{"revision": saved}); !errors.Is(err, companionlight.ErrChanged) {
		t.Fatal("cleared another configuration")
	}
	for _, draft := range []string{"first", "second"} {
		call("lightDraft", map[string]any{"draft": draft})
		state = call("lightSend", map[string]any{"draft": draft, "id": "request"})
	}
	if reply.String() != "replyreply" || len(state["lines"].([]companionlight.Line)) != 4 || state["draft"] != "" {
		t.Fatal("incomplete local turn")
	}
	call("lightDraft", map[string]any{"draft": "wait"})
	pending, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := s.Companion(pending, "lightSend", map[string]any{"revision": revision, "id": "request", "draft": "wait"})
		done <- err
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := s.Companion(ctx, "lightClear", map[string]any{"revision": revision}); !errors.Is(err, companionlight.ErrBusy) {
		t.Fatal("concurrent clear")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if state := call("lightLoad", nil); state["draft"] != "wait" || len(state["lines"].([]companionlight.Line)) != 4 {
		t.Fatal("cancelled reply persisted")
	}
	if state := call("lightClear", map[string]any{}); state["draft"] != "" || len(state["lines"].([]companionlight.Line)) != 0 || state["hasKey"] != true {
		t.Fatal("clear must keep configuration")
	}
	if state := call("lightForget", map[string]any{}); state["hasKey"] != false {
		t.Fatal("key not cleared")
	}
	store.locked = true
	if _, err := s.Companion(ctx, "lightDraft", map[string]any{"revision": revision, "draft": "later"}); !errors.Is(err, errLightStorage) {
		t.Fatal("failed write reported success")
	}
}
