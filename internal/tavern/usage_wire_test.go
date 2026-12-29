package tavern

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestUsageWireNormalization(t *testing.T) {
	u := wireUsage{requested: "client", startedAtMs: 22}
	observe := func(body string) {
		t.Helper()
		var frame response
		if err := json.Unmarshal([]byte(body), &frame); err != nil {
			t.Fatal(err)
		}
		u.observe(frame)
	}
	for _, body := range []string{`{}`, `{"usage":null}`, `{"usage":"unavailable"}`, `{"usage":[]}`} {
		observe(body)
		if u.last != nil {
			t.Fatal("fabricated report", u.last)
		}
	}
	observe(`{"model":"provider","usage":{"prompt_tokens":9007199254740993,"completion_tokens":2.75,"prompt_cache_hit_tokens":null,"prompt_tokens_details":{"cached_tokens":7}}}`)
	want := ReportedUsage{Model: "provider", StartedAtMs: 22, PromptTokens: 9007199254740993, CacheHitTokens: 7, CompletionTokens: 2}
	if u.last == nil || *u.last != want {
		t.Fatal(u.last)
	}
	observe(`{"usage":null}`)
	if u.last == nil || *u.last != want {
		t.Fatal("absent report replaced real counts")
	}
	observe(`{"usage":{"prompt_tokens":"5","prompt_cache_hit_tokens":0,"prompt_tokens_details":{"cached_tokens":9}}}`)
	if u.last == nil || *u.last != (ReportedUsage{Model: "client", StartedAtMs: 22}) {
		t.Fatal("explicit zero lost", u.last)
	}
}

func TestUsageWireBranchesAndContinuation(t *testing.T) {
	lib, card, c := searchChat(t, "{}")
	path, _ := lib.path(card, c.ID)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Stream   bool
			Messages []Message
		}
		if json.NewDecoder(r.Body).Decode(&input) != nil || !input.Stream {
			t.Error("not a streaming request")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		switch r.URL.Path {
		case "/chat/completions":
			io.WriteString(w, `data: {"choices":[{"delta":{"content":"左"}}],"usage":{"prompt_tokens":2}}

data: {"choices":[{"delta":{"content":"岸"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10}}

data: {"choices":[],"model":"returned","usage":{"prompt_tokens":12,"prompt_cache_hit_tokens":7,"prompt_tokens_details":{"cached_tokens":3},"completion_tokens":5,"foreign":"opaque-value"}}

data: [DONE]

`)
		case "/alt/chat/completions":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"choices":[{"message":{"content":"right"}}],"usage":{"prompt_tokens":20,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":3}}}`)
		case "/more/chat/completions":
			io.WriteString(w, `data: {"choices":[{"delta":{"content":"more"},"finish_reason":"stop"}],"usage":{"prompt_tokens":0,"completion_tokens":0}}

`)
		case "/unknown/chat/completions":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"choices":[{"message":{"content":"last"}}]}`)
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer server.Close()
	channel := func(suffix string) Channel {
		return Channel{Endpoint: server.URL + suffix, Model: "configured", Key: "private-value"}
	}
	start := time.Now().UnixMilli()
	var deltas []string
	got, err := lib.Generate(t.Context(), card, c.ID, "question", channel(""), Channel{}, func(text string) { deltas = append(deltas, text) })
	if err != nil || !slices.Equal(deltas, []string{"左", "岸"}) || got.Messages[1].Content != "左岸" {
		t.Fatal(err, deltas)
	}
	original := got.Branches[1].Node
	tr, err := readTree(path)
	if err != nil || tr[original].Usage == nil || tr[1].Usage != nil {
		t.Fatal(err)
	}
	report := *tr[original].Usage
	if report.Model != "returned" || report.StartedAtMs < start || report.StartedAtMs > time.Now().UnixMilli() || report.PromptTokens != 12 || report.CacheHitTokens != 7 || report.CompletionTokens != 5 {
		t.Fatal(report)
	}
	raw, err := os.ReadFile(path + ".tree")
	if err != nil || bytes.Contains(raw, []byte("private-value")) || bytes.Contains(raw, []byte("opaque-value")) {
		t.Fatal("unexpected wire data persisted", err)
	}

	next, err := lib.Regenerate(t.Context(), card, c.ID, original, channel("/alt"), Channel{}, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	alt := next.Branches[1].Node
	fresh := Library{dir: lib.dir}
	check := func(prompt, cache, completion int64) {
		t.Helper()
		rows, err := fresh.PathUsage(card, c.ID)
		if err != nil || len(rows) != 1 || rows[0].Model != "configured" || rows[0].ReplyCount != 1 || rows[0].PromptTokens != prompt || rows[0].CacheHitTokens != cache || rows[0].CompletionTokens != completion {
			t.Fatal(err, rows)
		}
	}
	check(20, 3, 2)
	if _, err = fresh.ContinueReply(t.Context(), card, c.ID, alt, channel("/more"), Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	check(0, 0, 0)
	if _, err = fresh.Impersonate(t.Context(), card, c.ID, channel("/alt"), func(string) {}); err != nil {
		t.Fatal(err)
	}
	check(0, 0, 0)
	if _, err = fresh.ContinueReply(t.Context(), card, c.ID, alt, channel("/unknown"), Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	tr, err = readTree(path)
	if err != nil || tr[alt].Usage != nil || tr[original].Usage == nil || *tr[original].Usage != report {
		t.Fatal("borrowed old usage or changed sibling", err)
	}
}

func TestUsageWireFailedCall(t *testing.T) {
	lib, card, c := searchChat(t, "{}")
	path, _ := lib.path(card, c.ID)
	const partial = `data: {"usage":{"prompt_tokens":80},"choices":[{"delta":{"content":"partial"}}]}

`
	for _, tc := range []struct{ name, body string }{
		{"truncated", partial},
		{"error", partial + "data: {\"error\":{\"code\":1}}\n\n"},
		{"malformed", partial + "data: {\n\n"},
		{"aborted", partial + "data: {\"choices\":[{\"finish_reason\":\"aborted\"}]}\n\ndata: [DONE]\n\n"},
		{"cancel", partial + "data: [DONE]\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			_, err := lib.Generate(ctx, card, c.ID, "input", Channel{Endpoint: server.URL, Model: "m"}, Channel{}, func(string) {
				if tc.name == "cancel" {
					cancel()
				}
			})
			if err == nil || tc.name == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			tr, err := readTree(path)
			if err != nil || len(tr) != 1 {
				t.Fatal("failed call wrote rows", err)
			}
		})
	}
}

func TestUsageWireGroup(t *testing.T) {
	lib, host, c := groupTurnFixture(t, "listOrder")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		count := "1"
		if strings.HasPrefix(r.URL.Path, "/helper/") {
			count = "9"
		}
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"RAW"}}],"usage":{"prompt_tokens":`+count+`}}

data: [DONE]

`)
	}))
	defer server.Close()
	main, helper := Channel{Endpoint: server.URL, Model: "primary"}, Channel{Endpoint: server.URL + "/helper", Model: "secondary"}
	if _, err := lib.GroupSend(t.Context(), host, c.ID, "Q", "", main, helper, func(GroupProgress) {}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err := lib.GroupSend(ctx, host, c.ID, "again", "", main, helper, func(progress GroupProgress) {
		if progress.Name == "Beta" && progress.Delta != "" {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	path, _ := lib.path(host, c.ID)
	tr, err := readTree(path)
	if err != nil || len(tr) != 6 || tr[1].Usage != nil || tr[4].Usage != nil {
		t.Fatal("wrong group snapshot", err)
	}
	for _, i := range []int{2, 3, 5} {
		model, n := "primary", int64(1)
		if i == 3 {
			model, n = "secondary", 9
		}
		if u := tr[i].Usage; u == nil || u.Model != model || u.PromptTokens != n {
			t.Fatal(i, u)
		}
	}
}

func TestMultiRequestUsage(t *testing.T) {
	const complete = `{"prompt_tokens":12,"prompt_cache_hit_tokens":3,"completion_tokens":7}`
	for _, tc := range []struct {
		last  string
		valid bool
	}{
		{"", true}, {complete, true}, {"null", false}, {"false", false}, {`{"completion_tokens":7}`, false},
		{`{"prompt_tokens":12,"prompt_tokens_details":{"cached_tokens":3},"completion_tokens":7}`, true},
		{`{"prompt_tokens":9223372036854775807,"prompt_cache_hit_tokens":3,"completion_tokens":7}`, false},
		{`{"prompt_tokens":12,"prompt_cache_hit_tokens":-1,"completion_tokens":7}`, false},
	} {
		var total wireUsage
		for request := 1; request <= 2; request++ {
			part := wireUsage{requested: "selected", startedAtMs: 1}
			part.observe(response{Usage: []byte(complete)})
			if request == 2 {
				part.observe(response{Usage: []byte(tc.last)})
			}
			if part.last == nil {
				t.Fatal("lost single request report")
			}
			total.include(request, part)
		}
		if (total.last != nil) != tc.valid {
			t.Fatalf("wrong totals for %q", tc.last)
		}
		if tc.valid && (total.last.PromptTokens != 24 || total.last.CompletionTokens != 14 || total.last.CacheHitTokens != 6 || total.last.Model != "selected") {
			t.Fatal("miscounted requests")
		}
	}
}
