package dsh

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

// Only the model is local test input. The Host claims the submitted prompt,
// assigns its turn, persists the reply and serves both follows.
func TestPetReplyEngine(t *testing.T) {
	if os.Getenv("DSH_PREFIX") == "" {
		t.Skip("DSH_PREFIX is unset, real DSH was not run")
	}
	const answer = "回环回复"
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			t.Error("unexpected model request")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, `data: {"id":"reply","choices":[{"index":0,"delta":{"role":"assistant","content":%q},"finish_reason":"stop"}]}

data: [DONE]

`, answer)
	}))
	defer model.Close()
	patch := filepath.Join(t.TempDir(), "local-model.json")
	config := fmt.Sprintf(`[
		{"id":"session-title-llm","disabled":true},
		{"id":"session-telemetry-otel","disabled":true},
		{"id":"desktop-product-telemetry","disabled":true},
		{"id":"llm-deepseek","disabled":true},
		{"id":"llm-deepseek-account","disabled":true},
		{"id":"llm-pi-ai","config":{"providers":{"loopback":{
			"api":"openai-completions","baseURL":"%s/v1","apiKeyEnv":"PET_LOOPBACK",
			"models":[{"id":"local","name":"Local","contextWindow":65536}]
		}}}},
		{"id":"agent-default-model","config":{"provider":"loopback","model":"local"}}
	]`, model.URL)
	if err := os.WriteFile(patch, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	base, token := testengine.Start(t, "--patch", patch)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	c, err := Login(ctx, base, token)
	if err != nil {
		t.Fatal("isolated Host login failed")
	}
	defer c.Close()
	if _, err := c.Call(ctx, "credentials/set", object{"ref": "PET_LOOPBACK", "value": uuid()}); err != nil {
		t.Fatal("local model configuration failed")
	}
	id, err := c.Create(ctx, "", "")
	request := uuid()
	if err != nil || c.Prompt(ctx, id, "问一句", request) != nil {
		t.Fatal("prompt admission failed")
	}
	for _, stage := range []string{"after admission", "completed snapshot"} {
		if got, err := c.PetReply(ctx, id, request); err != nil || got != answer {
			t.Fatal("missing the requested reply", stage)
		}
	}
	other, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	if got, err := c.PetReply(other, id, uuid()); got != "" || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("unrelated request did not wait for its own receipt")
	}
}
