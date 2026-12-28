package desktop

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

// Only the compatible model is on loopback. DSH must discover the model,
// register its route, read its own credential and persist the actual reply.
func TestProviderEngine(t *testing.T) {
	const answer = "航线已连接"
	discovery, credential := rand.Text(), rand.Text()
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/models":
			if r.Header.Get("Authorization") != "Bearer "+discovery {
				t.Error("discovery did not use the one-time input")
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":[{"id":"harbor","name":"Harbor","context_length":65536}]}`)
		case "POST /v1/chat/completions":
			var body struct{ Model string }
			if r.Header.Get("Authorization") != "Bearer "+credential || json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "harbor" {
				t.Error("reply did not use the chosen model and its saved credential")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, `data: {"id":"reply","choices":[{"index":0,"delta":{"role":"assistant","content":%q},"finish_reason":"stop"}]}

data: [DONE]

`, answer)
		default:
			t.Error("unexpected model endpoint")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer model.Close()
	patch := filepath.Join(t.TempDir(), "isolated.json")
	if err := os.WriteFile(patch, []byte(`[
		{"id":"session-title-llm","disabled":true},
		{"id":"session-telemetry-otel","disabled":true},
		{"id":"desktop-product-telemetry","disabled":true},
		{"id":"llm-deepseek","disabled":true},
		{"id":"llm-deepseek-account","disabled":true}
	]`), 0600); err != nil {
		t.Fatal(err)
	}
	base, token := testengine.Start(t, "--patch", patch)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	s := New(nil)
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal("isolated Host login failed")
	}
	c, generation, err := s.clientConnection()
	if err != nil {
		t.Fatal(err)
	}
	start, err := s.Providers(ctx, generation)
	if err != nil || !start.Writable || len(start.Providers) != 0 {
		t.Fatal("expected an empty custom catalog", err)
	}
	const api = "openai-completions"
	found, err := s.DiscoverProvider(ctx, generation, api, model.URL+"/v1", discovery)
	if err != nil || len(found.Models) != 1 || found.Models[0].ID != "harbor" {
		t.Fatal("missing discovered model", err)
	}
	draft := dsh.ProviderDraft{Name: "My gateway", API: api, BaseURL: found.BaseURL, Models: found.Models}
	created, err := s.CreateProvider(ctx, generation, start.Revision, draft)
	if err != nil || len(created.Providers) != 1 || created.CreatedID == "" || created.Providers[0].ID != created.CreatedID || created.Providers[0].Configured {
		t.Fatal("unconfirmed creation or unexpected credential", err)
	}
	id := created.CreatedID
	if _, err = s.SetProviderKey(ctx, generation, start.Revision, id, discovery); err == nil || err.Error() != "provider/conflict" {
		t.Fatal("stale settings were accepted", err)
	}
	ready, err := s.SetProviderKey(ctx, generation, created.Revision, id, credential)
	if err != nil || len(ready.Providers) != 1 || !ready.Providers[0].Configured {
		t.Fatal("credential not confirmed", err)
	}
	session, err := c.Create(ctx, t.TempDir(), "")
	if err != nil || s.ApplyChatOption(ctx, generation, session, ChatSetup{Provider: id, Model: "harbor"}) != nil {
		t.Fatal("unable to select new model")
	}
	const request = "7cdc6e6d-2e8a-438c-8026-67b644f0d9b8"
	if c.Prompt(ctx, session, "问候", request) != nil {
		t.Fatal("prompt rejected")
	}
	if got, err := c.PetReply(ctx, session, request); err != nil || got != answer {
		t.Fatal("reply not persisted")
	}
	if _, err = s.RemoveProvider(ctx, "retired", ready.Revision, id); !errors.Is(err, errDisconnected) {
		t.Fatal("wrong connection accepted")
	}
	cleared, err := s.RemoveProviderKey(ctx, generation, ready.Revision, id)
	if err != nil || len(cleared.Providers) != 1 || cleared.Providers[0].Configured {
		t.Fatal("credential removal not confirmed", err)
	}
	after, err := s.RemoveProvider(ctx, generation, cleared.Revision, id)
	if err != nil || len(after.Providers) != 0 {
		t.Fatal("route removal not confirmed", err)
	}
}
