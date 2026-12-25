package desktop

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestCompanionConnection(t *testing.T) {
	var writes atomic.Int32
	login := func() string {
		credential := rand.Text()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/" {
				http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: credential})
				http.Redirect(w, r, "/test", http.StatusSeeOther)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/dsh-go/v1/companion":
				io.WriteString(w, `{"storeId":"same","revision":1,"state":{},"capabilities":{"memories":true}}`)
			case "/dsh-go/v1/companion/memories/clear":
				writes.Add(1)
				var args map[string]any
				if json.NewDecoder(r.Body).Decode(&args) != nil || len(args) != 2 || args["storeId"] != "same" || args["expectedRevision"] != 1.0 {
					t.Error("unexpected revision or leaked connection id")
				}
				io.WriteString(w, `{"storeId":"same","revision":2,"deletedCount":1}`)
			default:
				t.Error("unexpected operation")
				w.WriteHeader(404)
			}
		}))
		t.Cleanup(server.Close)
		return server.URL + "/?token=" + credential
	}
	s := New(nil)
	defer s.ServiceShutdown()
	ctx := t.Context()
	open := func() string {
		if _, err := s.Connect(ctx, login()); err != nil {
			t.Fatal(err)
		}
		value, err := s.Companion(ctx, "state", nil)
		if err != nil {
			t.Fatal(err)
		}
		return value.(map[string]any)["connection"].(string)
	}
	old, current := open(), open()
	params := map[string]any{"connection": old, "storeId": "same", "expectedRevision": 1}
	for _, op := range []string{"remember", "context", "clear", "forget", "memories", "interact"} {
		if _, err := s.Companion(ctx, op, params); !errors.Is(err, companionChanged) {
			t.Error("stale action accepted", op)
		}
	}
	if _, err := s.ExportCompanion(ctx, old, "same", 1); !errors.Is(err, companionChanged) {
		t.Error("stale export accepted")
	}
	params["connection"] = current
	if _, err := s.Companion(ctx, "clear", params); err != nil || params["connection"] != current || writes.Load() != 1 {
		t.Fatal("wrong host, replay or mutated request", err)
	}
}
