package companionlight

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func oneLine() []Line { return []Line{{Role: "user", Text: "你好"}} }

func TestLightEndpointAndRequest(t *testing.T) {
	m := DeepSeek()
	if m.Validate() != ErrNoKey {
		t.Fatal("DeepSeek needs a key")
	}
	m.APIKey = "sample-for-test"
	b, _ := json.Marshal(m)
	if strings.Contains(string(b)+fmt.Sprintf("%v %+v %#v", m, m, m), m.APIKey) {
		t.Fatal("configuration disclosed a key")
	}
	req, err := request(t.Context(), m, "persona", oneLine())
	if err != nil || req.URL.String() != "https://api.deepseek.com/anthropic/v1/messages" ||
		req.Header.Get("x-api-key") != m.APIKey || req.Header.Get("anthropic-version") != "2023-06-01" ||
		req.Header.Get("authorization") != "" || req.Header.Get("Accept") != "text/event-stream" {
		t.Fatal("incorrect Messages request")
	}
	var body object
	if json.NewDecoder(req.Body).Decode(&body) != nil || !reflect.DeepEqual(body, object{
		"system": "persona", "model": "deepseek-flash", "stream": true, "max_tokens": float64(800),
		"thinking": object{"type": "disabled"}, "messages": []any{object{"role": "user", "content": "你好"}},
	}) {
		t.Fatal("incorrect DeepSeek body")
	}
	for _, tc := range []struct{ api, raw, endpoint string }{
		{AnthropicMessages, "https://EXAMPLE.org/a%2Fb/v1/", "https://example.org/a%2Fb/v1/messages"},
		{AnthropicMessages, "https://example.org/v1/messages/", "https://example.org/v1/messages"},
		{AnthropicMessages, "https://example.org/custom/V1/Messages/", "https://example.org/custom/v1/messages"},
		{OpenAICompletions, "http://[::1]:8545", "http://[::1]:8545/chat/completions"},
		{OpenAICompletions, "http://localhost:8000/v1/chat/completions/", "http://localhost:8000/v1/chat/completions"},
		{"openai-responses", "https://example.org", ""},
		{AnthropicMessages, "http://localhost.example.org", ""},
		{AnthropicMessages, "https://example.org?secret", ""},
		{AnthropicMessages, "https://example.org/#", ""},
		{OpenAICompletions, "https://test@example.org", ""},
		{OpenAICompletions, "ftp://localhost", ""},
	} {
		test := Mind{API: tc.api, BaseURL: tc.raw, Model: "test"}
		if endpoint, err := test.Endpoint(); endpoint != tc.endpoint || (err == nil) != (tc.endpoint != "") {
			t.Error("incorrect endpoint validation for", tc.raw)
		}
	}
	m.API, m.BaseURL = OpenAICompletions, "https://api.openai.com/v1"
	req, err = request(t.Context(), m, "persona", oneLine())
	body = nil
	if err != nil || json.NewDecoder(req.Body).Decode(&body) != nil || body["max_completion_tokens"] != 4096.0 ||
		body["max_tokens"] != nil || body["thinking"] != nil {
		t.Fatal("OpenAI allowance")
	}
	for _, key := range []string{"sample\r\nHeader: test", "TEST_KEY=value", "'quoted'"} {
		m.APIKey = key
		if m.Validate() != ErrBadKey {
			t.Error("invalid key accepted")
		}
	}
}

func TestLightHistoryWindow(t *testing.T) {
	lines := []Line{{"user", "outside"}, {"assistant", "outside"}}
	for range 22 {
		lines = append(lines, Line{"user", "问"})
	}
	lines = append(lines, Line{"assistant", "答"}, Line{"user", " 原文 "})
	got, err := messages(lines)
	if err != nil || !reflect.DeepEqual(got, []message{{"user", strings.Repeat("问\n", 21) + "问"}, {"assistant", "答"}, {"user", " 原文 "}}) {
		t.Fatal("wrong history window or joining")
	}
	got, err = messages([]Line{{"assistant", "opening"}, {"user", "text"}})
	if err != nil || !reflect.DeepEqual(got, []message{{"user", "text"}}) {
		t.Fatal("unpaired greeting")
	}
	for _, invalid := range [][]Line{nil, {{"assistant", "alone"}}, {{"system", "extra"}, {"user", "text"}}} {
		if _, err := messages(invalid); err != ErrInvalid {
			t.Error("invalid context accepted")
		}
	}
}

func TestLightStreamHTTP(t *testing.T) {
	m := Mind{API: OpenAICompletions, Model: "demo", APIKey: "sample-for-test"}
	first := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body object
		if r.Method != "POST" || r.URL.Path != "/service/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+m.APIKey ||
			r.Header.Get("x-api-key") != "" || r.Header.Get("Content-Type") != "application/json" ||
			json.NewDecoder(r.Body).Decode(&body) != nil || !reflect.DeepEqual(body, object{
			"model": "demo", "stream": true, "stream_options": object{"include_usage": true}, "max_tokens": float64(4096),
			"messages": []any{object{"role": "system", "content": "system"}, object{"role": "user", "content": "你好"}},
		}) {
			t.Error("incorrect Chat Completions wire request")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"你"}}]}`)
		fmt.Fprintln(w)
		w.(http.Flusher).Flush()
		select {
		case <-first:
		case <-r.Context().Done():
			return
		}
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"好"},"finish_reason":"stop"}]}`)
		fmt.Fprintln(w)
		fmt.Fprintln(w, `data: {"choices":[],"usage":{"prompt_tokens":9,"prompt_tokens_details":{"cached_tokens":2},"completion_tokens":2}}`)
		fmt.Fprintln(w)
	}))
	defer server.Close()
	m.BaseURL = server.URL + "/service/v1/"
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var words []string
	u, err := Stream(ctx, m, "system", oneLine(), func(text string) {
		words = append(words, text)
		if len(words) == 1 {
			close(first)
		}
	})
	if err != nil || !reflect.DeepEqual(words, []string{"你", "好"}) || u.Terminal != "complete" || !u.Complete ||
		u.HTTPStatus != 200 || u.StopReason != "end_turn" || *u.InputUncached != 7 || *u.InputCacheRead != 2 || *u.OutputTokens != 2 {
		t.Fatal("expected streamed words followed by final frame counts")
	}
}

func TestLightRefusalAndRedirect(t *testing.T) {
	var redirected atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected.Store(true) }))
	defer other.Close()
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{401, "private response", ErrBadKey}, {404, "", ErrNoModel}, {402, "", ErrNoCredit},
		{400, "Model Not Exist", ErrNoModel}, {403, "用户余额不足", ErrNoCredit},
		{429, "insufficient_quota", ErrNoCredit}, {429, "", ErrBusy}, {400, "other", ErrServer},
		{500, strings.Repeat("x", 512) + "insufficient balance", ErrServer},
		{302, "", ErrServer}, {307, "", ErrServer},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if tc.status == 302 || tc.status == 307 {
				w.Header().Set("Location", other.URL)
			}
			w.WriteHeader(tc.status)
			io.WriteString(w, tc.body)
		}))
		m := Mind{API: AnthropicMessages, BaseURL: server.URL, Model: "model", APIKey: "example-for-test"}
		u, err := Stream(t.Context(), m, "", oneLine(), nil)
		server.Close()
		if err != tc.want || u.Terminal != "http_error" || u.Complete || u.HTTPStatus != tc.status {
			t.Error("incorrect refusal", tc.status)
		}
	}
	if redirected.Load() {
		t.Fatal("followed a redirect")
	}
}

func TestLightMessagesStopReleasesBody(t *testing.T) {
	const sample = "synthetic-test-value"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body object
		if r.URL.Path != "/prefix/v1/messages" || r.Header.Get("X-Api-Key") != sample ||
			json.NewDecoder(r.Body).Decode(&body) != nil || body["max_tokens"] != 4096.0 || body["thinking"] != nil {
			t.Error("unexpected compatible service request")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, firstDelta)
		fmt.Fprintf(w, "data: {\"type\":\"message_delta\",\"usage\":{\"input_tokens\":1,\"private\":%q},\"delta\":{\"stop_reason\":%q}}\n\n", sample, sample)
		io.WriteString(w, messageStop)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	m := Mind{API: AnthropicMessages, BaseURL: server.URL + "/prefix", Model: "demo", APIKey: sample}
	var text string
	u, err := Stream(ctx, m, "", oneLine(), func(delta string) { text += delta })
	data, _ := json.Marshal(u)
	if err != nil || !u.Complete || text != "先说一句" || *u.InputUncached != 1 || strings.Contains(string(data), sample) {
		t.Fatal("unexpected reply or non-public metadata in receipt")
	}
}
