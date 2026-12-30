package companionlight

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"
)

const (
	firstDelta  = "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"先说一句\"}}\n\n"
	messageStop = "data: {\"type\":\"message_stop\"}\n\n"
)

func readOneByte(t *testing.T, body string, openAI bool) (string, Usage, error) {
	t.Helper()
	var words strings.Builder
	r := reply{openAI: openAI, emit: func(delta string) { words.WriteString(delta) }}
	err := r.read(t.Context(), iotest.OneByteReader(strings.NewReader(body)), func() {})
	return words.String(), r.Usage, err
}

func TestLightMessagesSettlement(t *testing.T) {
	body := `event: message
data: {"type":"message_start","message":{"usage":{"input_tokens":99,"output_tokens":1}}}

data: {"type":"ping"}

data: {"type":"content_block_start","content_block":{"type":"thinking","thinking":"private"}}

data: {"type":"content_block_delta","delta":{"type":"input_json_delta","text":"private"}}

data: {"type":"content_block_start",
: heartbeat
data: "content_block":{"type":"text","text":"你好"}}

` + firstDelta + `data: {"type":"message_delta","usage":{"input_tokens":99,"cache_creation_input_tokens":9,"output_tokens":55}}

data: {"type":"message_delta","usage":{"input_tokens":6,"cache_read_input_tokens":0,"output_tokens":12},
data: "delta":{"stop_reason":"end_turn"}}

`
	for _, ending := range []string{"\r", "\n", "\r\n"} {
		text, u, err := readOneByte(t, strings.ReplaceAll(body+messageStop, "\n", ending), false)
		if err != nil || text != "你好先说一句" || !u.Complete || u.Terminal != "complete" || u.StopReason != "end_turn" ||
			u.InputCacheWrite != nil || *u.InputCacheRead != 0 || *u.InputUncached != 6 || *u.OutputTokens != 12 {
			t.Fatal("wrong message, line framing, or cumulative usage")
		}
	}
	for _, tail := range []string{"", strings.TrimSuffix(messageStop, "\n"), "data: [DONE]\n\n"} {
		_, u, err := readOneByte(t, body+tail, false)
		if err != ErrNetwork || u.Complete || u.Terminal != "incomplete" || *u.OutputTokens != 12 {
			t.Fatal("expected unfinished receipt")
		}
	}
	_, u, err := readOneByte(t, body+`data: {"type":"message_delta","usage":{"input_tokens":-1,"cache_read_input_tokens":"7","output_tokens":3.5}}

`+messageStop, false)
	if err != nil || u.OutputTokens != nil || u.InputUncached != nil || u.InputCacheRead != nil {
		t.Fatal("invented counts")
	}
}

func TestLightOpenAIThinkingAndFinish(t *testing.T) {
	const hidden = `data: {"choices":[{"delta":{"reasoning_content":"private","content":"\n<thi"}}]}

data: {"choices":[{"delta":{"content":"nk>hidden</thi"}}]}

data: {"choices":[{"delta":{"content":"nk>\n回答"}},{"delta":{"content":"another choice"}}]}

`
	for _, tc := range []struct{ reason, terminal string }{{"length", "max_tokens"}, {"content_filter", "refusal"}, {"stop", "complete"}} {
		text, u, err := readOneByte(t, hidden+`data: {"choices":[{"finish_reason":"`+tc.reason+`"}]}

data: {"usage":{"prompt_tokens":10,"prompt_cache_hit_tokens":3,"completion_tokens":2}}

data: [DONE]

`, true)
		if err != nil || text != "回答" || !u.Complete || u.Terminal != tc.terminal || *u.InputUncached != 7 || *u.InputCacheRead != 3 {
			t.Fatal("hidden content, stop reason, or cache accounting")
		}
	}
	text, u, err := readOneByte(t, hidden, true)
	if text != "回答" || err != ErrNetwork || u.Complete {
		t.Fatal("premature completion")
	}
	for _, tc := range []struct{ a, b, want string }{{"<", "3", "<3"}, {"<", "", "<"}, {"<think>", "private", ""}} {
		text, _, err := readOneByte(t, `data: {"choices":[{"delta":{"content":"`+tc.a+`"}}]}

data: {"choices":[{"delta":{"content":"`+tc.b+`"}}]}

data: [DONE]

`, true)
		if err != nil || text != tc.want {
			t.Fatal("wrong tag boundary")
		}
	}
}

func TestLightProviderErrors(t *testing.T) {
	for _, tc := range []struct {
		frame string
		want  error
	}{
		{`{"type":"error","error":{"type":"overloaded_error","message":"private"}}`, ErrBusy},
		{`{"error":{"type":"rate_limit_error"}}`, ErrBusy},
		{`{"error":{"code":401}}`, ErrBadKey},
		{`{"error":{"code":400,"message":"invalid model"}}`, ErrNoModel},
		{`{"error":"insufficient credit"}`, ErrNoCredit},
		{`{"error":"private service note"}`, ErrServer},
	} {
		for _, openAI := range []bool{true, false} {
			_, u, err := readOneByte(t, "data: "+tc.frame+"\n\n"+messageStop, openAI)
			if err != tc.want || u.Complete || u.Terminal != "provider_error" {
				t.Fatal("provider failure was not isolated")
			}
		}
	}
}

func TestLightFrameLimit(t *testing.T) {
	for _, ending := range []string{"\n", "\r", "\r\n"} {
		field := strings.Repeat("x", maxEventBytes-len(ending)) + ending
		comments := ":" + strings.Repeat("x", maxEventBytes-1) + ending
		for _, bad := range []string{field + "x", "x" + field, "data: x" + ending + field, ":" + strings.Repeat("x", maxEventBytes)} {
			_, u, err := readOneByte(t, bad, false)
			if err != ErrServer || u.Complete || u.Terminal != "provider_error" {
				t.Fatal("event exceeded the wire budget")
			}
		}
		complete := field + comments + ending + field + ending + messageStop + strings.Repeat("x", maxEventBytes+1)
		if _, u, err := readOneByte(t, complete, false); err != nil || !u.Complete {
			t.Fatal("valid fields or ignored tail rejected")
		}
	}
}

func TestLightCancellationAndTimeout(t *testing.T) {
	for _, mode := range []string{"before", "headers", "idle", "note", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			released := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				defer close(released)
				io.Copy(io.Discard, r.Body)
				if r.Header.Get("Authorization") != "" || r.Header.Get("X-Api-Key") != "" {
					t.Error("unexpected key")
				}
				if mode != "headers" {
					if mode == "note" {
						w.WriteHeader(http.StatusUnauthorized)
					}
					io.WriteString(w, firstDelta)
					w.(http.Flusher).Flush()
				}
				<-r.Context().Done()
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			if mode == "before" {
				cancel()
			}
			headers := 2 * time.Second
			if mode == "headers" {
				headers = 150 * time.Millisecond
			}
			m := Mind{API: AnthropicMessages, BaseURL: server.URL, Model: "demo"}
			u, err := stream(ctx, m, "", oneLine(), func(string) {
				if mode == "cancel" {
					cancel()
				}
			}, headers, 100*time.Millisecond, 100*time.Millisecond)
			switch mode {
			case "before":
				if err != context.Canceled || calls.Load() != 0 {
					t.Fatal("pre-cancelled request sent")
				}
				return
			case "cancel":
				if err != context.Canceled || u.Terminal != "cancelled" {
					t.Fatal("cancelled stream did not stop")
				}
			case "note":
				if err != ErrBadKey || u.Terminal != "http_error" {
					t.Fatal("lost status on hanging response")
				}
			default:
				if err != ErrNetwork || u.Terminal != "network_error" {
					t.Fatal("missing timeout")
				}
			}
			select {
			case <-released:
			case <-time.After(time.Second):
				t.Fatal("response not released")
			}
		})
	}
}
