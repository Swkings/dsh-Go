package tavern

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDirectToolRequest(t *testing.T) {
	channel := Channel{Model: "planner", Key: "test-secret"}
	for _, host := range []string{"https://api.deepseek.com/v1", "https://generic.invalid/deepseek"} {
		target, _ := endpoint(host)
		raw, err := channel.directRequest(target, map[string]string{"history": "input"})
		if err != nil || strings.Contains(string(raw), channel.Key) {
			t.Fatal("unsafe request body")
		}
		var body map[string]any
		if json.Unmarshal(raw, &body) != nil {
			t.Fatal("invalid body")
		}
		strict := strings.Contains(host, "api.deepseek.com")
		tools := body["tools"].([]any)
		tool := tools[0].(map[string]any)
		fn := tool["function"].(map[string]any)
		thinking, hasThinking := body["thinking"].(map[string]any)
		_, hasStrict := fn["strict"]
		if len(tools) != 1 || tool["type"] != "function" || fn["name"] != "direct" || hasStrict != strict || hasThinking != strict ||
			strict && (fn["strict"] != true || thinking["type"] != "disabled") {
			t.Fatal("incorrect provider options")
		}
		choice := body["tool_choice"].(map[string]any)
		if choice["type"] != "function" || choice["function"].(map[string]any)["name"] != "direct" {
			t.Fatal("not forced direct")
		}
		checkObject := func(raw any, size int) map[string]any {
			t.Helper()
			schema := raw.(map[string]any)
			props := schema["properties"].(map[string]any)
			required := schema["required"].([]any)
			if schema["type"] != "object" || schema["additionalProperties"] != false || len(props) != size || len(required) != size {
				t.Fatal("open schema")
			}
			for _, key := range required {
				if props[key.(string)] == nil {
					t.Fatal("unknown required key")
				}
			}
			return props
		}
		fields := checkObject(fn["parameters"], 5)
		checkObject(fields["events"].(map[string]any)["items"], 2)
		checkObject(fields["suggestions"].(map[string]any)["items"], 2)
		refs := fields["prefetch"].(map[string]any)["items"].(map[string]any)["anyOf"].([]any)
		checkObject(refs[0], 3)
		checkObject(refs[1], 2)
	}
	input := strings.Repeat("界", 349524) + "<>"
	if _, err := channel.directRequest("http://localhost", input); err != nil {
		t.Fatal(err)
	}
	if _, err := channel.directRequest("http://localhost", input+"!"); err == nil || err.Error() != "tavern/director-input-limit" {
		t.Fatal("ignored 1 MiB input budget")
	}
	if _, err := channel.directRequest("http://localhost", map[string]any{"private": make(chan int)}); err == nil || err.Error() != "tavern/invalid-director-input" {
		t.Fatal("invalid JSON input")
	}
}

func directWireCall(arguments string) string {
	arg, _ := json.Marshal(arguments)
	return `{"id":"one","type":"function","function":{"name":"direct","arguments":` + string(arg) + `}}`
}

func directMessage(calls string) string {
	return `{"choices":[{"message":{"content":"ignore","reasoning_content":"private","tool_calls":[` + calls + `]},"finish_reason":"tool_calls"}]}`
}

func directEvent(calls, finish string) string {
	return "data: " + `{"choices":[{"delta":{"tool_calls":[` + calls + `]},"finish_reason":` + finish + `}]}` + "\r\n\r\n"
}

func TestDirectWireHTTP(t *testing.T) {
	first, second, _ := strings.Cut(directFixture, "风")
	head := directEvent(`{"index":2,`+directWireCall(first)[1:], "null")
	tail, _ := json.Marshal("风" + second)
	end := directEvent(`{"index":2,"id":"one","function":{"arguments":`+string(tail)+`}}`, `"stop"`)
	stream := ": keepalive\r\n\r\n" + head + end + "data: {\"choices\":[],\"usage\":{}}\n\ndata: [DONE]\n\n"
	for _, streaming := range []bool{false, true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Model     string
				Messages  []Message
				Stream    *bool
				MaxTokens int `json:"max_tokens"`
			}
			if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-key" ||
				json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "planner" || req.Stream == nil || *req.Stream || req.MaxTokens != 4096 ||
				len(req.Messages) != 2 || req.Messages[0].Role != "system" || !strings.Contains(req.Messages[0].Content, "group.speaker") ||
				req.Messages[1] != (Message{Role: "user", Content: `{"history":"输入"}`}) {
				t.Error("bad request")
			}
			if !streaming {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				io.WriteString(w, directMessage(directWireCall(directFixture)))
				return
			}
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			pos := strings.Index(stream, "风") + 1
			io.WriteString(w, stream[:pos])
			w.(http.Flusher).Flush()
			io.WriteString(w, stream[pos:])
		}))
		c := Channel{Endpoint: srv.URL + "/v1", Model: "planner", Key: "test-key"}
		out, err := c.direct(t.Context(), map[string]string{"history": "输入"}, "小王")
		srv.Close()
		if err != nil || out.Beat != "风起。" || out.Notes != "{{user}}" {
			t.Fatalf("stream=%v: %v", streaming, err)
		}
	}
}

func TestDirectWireReject(t *testing.T) {
	call := directWireCall(directFixture)
	message := directMessage(call)
	for _, body := range []string{
		message + "{}", directMessage(""), directMessage(call + "," + call),
		strings.Replace(message, "one", "", 1), strings.Replace(message, "direct", "other", 1),
		strings.Replace(message, `"function"`, `"custom"`, 1),
		strings.Replace(message, `"finish_reason":"tool_calls"`, `"finish_reason":"length"`, 1),
		strings.Replace(message, `"finish_reason":"tool_calls"`, `"finish_reason":null`, 1),
		directMessage(`{"id":"one","type":"function","function":{"name":"direct","arguments":` + directFixture + `}}`),
		directMessage(directWireCall(strings.Repeat(" ", 1024*1024) + directFixture)),
		`{"error":{"message":"private"}}`,
	} {
		if result, err := readDirectOutput(strings.NewReader(body), false, ""); result != nil || err != errInvalidDirectOutput {
			t.Fatal("invalid complete call accepted or error leaked")
		}
	}
	fragment := `{"index":0,` + call[1:]
	first := directEvent(fragment, "null")
	end := directEvent("", `"stop"`)
	for _, body := range []string{
		first, first + "data: [DONE]\n\n", first + end + end, first + end + first,
		directEvent(call, `"stop"`), directEvent(strings.Replace(fragment, "0", "-1", 1), `"stop"`),
		first + directEvent(`{"index":0,"id":"other"}`, `"stop"`),
		first + directEvent(`{"index":1,"id":"one"}`, `"stop"`),
		first + directEvent(`{"index":0,"function":{"arguments":null}}`, `"stop"`),
		first + "data: {\"error\":\"private\"}\n\n" + end,
	} {
		if result, err := readDirectOutput(strings.NewReader(body), true, ""); result != nil || err != errInvalidDirectOutput {
			t.Fatal("invalid stream accepted or error leaked")
		}
	}
}

func TestDirectWireCancelAndHTTPError(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if strings.HasPrefix(r.URL.Path, "/fail/") {
			http.Error(w, "private "+r.Header.Get("Authorization"), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, directEvent(`{"index":0,`+directWireCall(directFixture)[1:], `"stop"`))
		w.(http.Flusher).Flush()
		cancel()
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
			t.Error("cancellation did not close stream")
		}
	}))
	defer srv.Close()
	c := Channel{Endpoint: srv.URL + "/fail", Model: "planner", Key: "test-secret"}
	if result, err := c.direct(t.Context(), "private", ""); result != nil || err == nil || err.Error() != "tavern/model-http-502" {
		t.Fatal("HTTP failure not sanitized")
	}
	c.Endpoint = srv.URL
	if result, err := c.direct(ctx, "private", ""); result != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled result must not publish")
	}
}
