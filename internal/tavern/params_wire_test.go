package tavern

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestParamsWireDeepSeek(t *testing.T) {
	params := GenerationParams{TopP: new(0.0)}
	for base, want := range map[string]float64{
		"https://API.deepseek.com/v1":      0x1p-52,
		"https://api.deepseek.com.invalid": 0,
		"http://127.0.0.1":                 0,
	} {
		target, err := endpoint(base)
		if err != nil {
			t.Fatal(err)
		}
		body := map[string]any{}
		params.applyRequest(target, body)
		if body["top_p"] != want || *params.TopP != 0 {
			t.Fatal(base, body)
		}
	}
	params.TopP = new(-0.5)
	body := map[string]any{}
	params.applyRequest("https://api.deepseek.com/beta/chat/completions", body)
	if body["top_p"] != -0.5 {
		t.Fatal(body)
	}
}

func TestParamsWireBudgetAfterOverrides(t *testing.T) {
	// Old saved presets have budgets but no Params field.
	p := &promptPreset{Context: 8192, Response: 640}
	header := node{}
	got := header.effectiveParams(p)
	if *got.Context != 8192 || *got.Response != 640 {
		t.Fatal(got)
	}
	header.Row = fields{"chat_metadata": json.RawMessage(`{"dshgo":{"deepseek":{"sessionId":"one"}}}`)}
	header.Overrides = GenerationParams{Context: new(4096), Response: new(3200)}
	got = header.effectiveParams(p)
	if *got.Context != 65536 || *got.Response != 3200 {
		t.Fatal(got)
	}
	header.Overrides = GenerationParams{Context: new(98304), Response: new(512)}
	got = header.effectiveParams(nil)
	if *got.Context != 98304 || *got.Response != 2000 || *header.Overrides.Response != 512 {
		t.Fatal(got)
	}
}

func paramsServer(t *testing.T) (Channel, <-chan map[string]any) {
	t.Helper()
	requests := make(chan map[string]any, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		requests <- req
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"reply"}}]}`)
	}))
	t.Cleanup(server.Close)
	return Channel{Endpoint: server.URL, Model: "deepseek-chat"}, requests
}

func TestParamsWireHTTP(t *testing.T) {
	channel, requests := paramsServer(t)
	old := "distant-" + strings.Repeat("远", 1600)
	lib, card, chat := searchChat(t, `{}
{"name":"User","mes":"`+old+`","is_user":true}
{"name":"阿南","mes":"recent-turn"}`)
	preset, err := lib.ImportPreset("wire", []byte(`{
        "temperature":0.8,"top_p":0.6,"presence_penalty":0.5,"frequency_penalty":-0.4,
        "openai_max_context":8192,"openai_max_tokens":512,
        "seed":11,"custom_url":"ignored","stream_openai":false,"top_k":12
    }`))
	if err != nil {
		t.Fatal(err)
	}
	send := func(choice PromptChoice, want map[string]any) string {
		t.Helper()
		if _, err := lib.SetPrompts(card, chat.ID, choice); err != nil {
			t.Fatal(err)
		}
		fresh := Library{dir: lib.dir}
		if _, err := fresh.Generate(t.Context(), card, chat.ID, "budget={{maxContext}}/{{maxResponse}}/{{maxPrompt}}", channel, Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
		body := <-requests
		messages := string(encoded(body["messages"]))
		delete(body, "messages")
		if !reflect.DeepEqual(body, want) {
			t.Fatalf("sent %v, want %v", body, want)
		}
		return messages
	}
	overrides := GenerationParams{Temperature: new(0.0), TopP: new(0.0), PresencePenalty: new(-0.25), Context: new(512), Response: new(128)}
	trimmed := send(PromptChoice{PresetID: preset.ID, Overrides: &overrides}, map[string]any{
		"model": channel.Model, "stream": true, "temperature": 0.0, "top_p": 0.0,
		"presence_penalty": -0.25, "frequency_penalty": -0.4, "max_tokens": 128.0,
	})
	if strings.Contains(trimmed, "distant-") || !strings.Contains(trimmed, "recent-turn") || !strings.Contains(trimmed, "budget=512/128/384") {
		t.Fatal("wrong history or macro budgets", trimmed)
	}
	restored := send(PromptChoice{PresetID: preset.ID, Overrides: &GenerationParams{}}, map[string]any{
		"model": channel.Model, "stream": true, "temperature": 0.8, "top_p": 0.6,
		"presence_penalty": 0.5, "frequency_penalty": -0.4, "max_tokens": 512.0,
	})
	if !strings.Contains(restored, old) || !strings.Contains(restored, "budget=8192/512/7680") {
		t.Fatal("lost original preset")
	}
	send(PromptChoice{}, map[string]any{"model": channel.Model, "stream": true})
}

func TestParamsWireGroupWithoutPreset(t *testing.T) {
	main, requests := paramsServer(t)
	helper := Channel{Endpoint: main.Endpoint, Model: "helper"}
	lib, host, c := groupTurnFixture(t, "listOrder")
	choice := PromptChoice{Overrides: &GenerationParams{Response: new(128), FrequencyPenalty: new(0.5)}}
	if _, err := lib.SetPrompts(host, c.ID, choice); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.GroupSend(t.Context(), host, c.ID, "Q", "", main, helper, func(GroupProgress) {}); err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{main.Model, helper.Model} {
		req := <-requests
		delete(req, "messages")
		if !reflect.DeepEqual(req, map[string]any{
			"model": model, "stream": true, "temperature": 1.0, "top_p": 1.0,
			"presence_penalty": 0.0, "frequency_penalty": 0.5, "max_tokens": 128.0,
		}) {
			t.Fatal(model, req)
		}
	}
}
