package tavern

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestDeepSeekImportedRequestBudget(t *testing.T) {
	// Keep a turn larger than a normal preset, but not the preceding giant
	// turn, until a roomier user preset is chosen. Opening text is card data.
	old := "distant-" + strings.Repeat("远", 66000)
	recent := "recent-" + strings.Repeat("近", 6000)
	a, sessions := deepSeekArchive(t, map[string]string{"long": `{"title":"小满","current_message_id":6,"messages":[
		{"id":1,"role":"USER","fragments":[{"type":"REQUEST","content":"你以后叫小满"}]},
		{"id":2,"parent_id":1,"fragments":[{"type":"RESPONSE","content":"好，我是小满"}]},
		{"id":3,"parent_id":2,"role":"USER","fragments":[{"type":"REQUEST","content":"` + old + `"}]},
		{"id":4,"parent_id":3,"fragments":[{"type":"THINK","content":"private-thought"},{"type":"RESPONSE","content":"` + recent + `"}]},
		{"id":5,"parent_id":4,"fragments":[{"type":"TEMPLATE_RESPONSE","content":"filtered-answer"}]},
		{"id":6,"parent_id":5,"role":"USER","fragments":[{"type":"REQUEST","content":"还在吗"}]},
		{"id":7,"parent_id":4,"fragments":[{"type":"RESPONSE","content":"inactive-alternative"}]}
	]}`})
	lib := Library{dir: t.TempDir()}
	items, err := lib.ImportDeepSeek(t.Context(), a, sessions)
	if err != nil || len(items) != 1 {
		t.Fatal(err, items)
	}
	card, id := items[0].CardID, items[0].ChatID

	type request struct {
		MaxTokens *int      `json:"max_tokens"`
		Messages  []Message `json:"messages"`
	}
	requests := make(chan request, 1)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		var body request
		if err != nil || json.Unmarshal(raw, &body) != nil {
			t.Error("invalid body", err)
		}
		for _, bad := range []string{"private-thought", "filtered-answer", "inactive-alternative", "openai_max_context"} {
			if strings.Contains(string(raw), bad) {
				t.Error("unexpected request content", bad)
			}
		}
		requests <- body
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"response"}}]}`)
	}))
	defer model.Close()
	send := func(chat string) request {
		t.Helper()
		fresh := Library{dir: lib.dir}
		channel := Channel{Endpoint: model.URL, Model: "deepseek-chat"}
		if _, err := fresh.Generate(t.Context(), card, chat, "我回来了 {{maxContext}}/{{maxResponse}}/{{maxPrompt}}", channel, Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
		return <-requests
	}
	check := func(limit int, expected string, includeOld bool) {
		t.Helper()
		body := send(id)
		if body.MaxTokens == nil || *body.MaxTokens != limit {
			t.Fatal("wrong request limit", body.MaxTokens)
		}
		if !slices.Contains(body.Messages, Message{"user", "我回来了 " + expected}) ||
			!slices.Contains(body.Messages, Message{"assistant", recent}) ||
			slices.Contains(body.Messages, Message{"user", old}) != includeOld {
			t.Fatal("incorrect history or expanded budget", expected)
		}
		for _, value := range []string{"接着最后一条", "好，我是小满", "还在吗"} {
			if !slices.ContainsFunc(body.Messages, func(m Message) bool { return strings.Contains(m.Content, value) }) {
				t.Fatal("missing continuity", value)
			}
		}
	}
	check(2000, "65536/2000/63536", false)

	choose := func(raw string) PromptChoice {
		t.Helper()
		p, err := lib.ImportPreset("history", []byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		choice := PromptChoice{PresetID: p.ID}
		if _, err = lib.SetPrompts(card, id, choice); err != nil {
			t.Fatal(err)
		}
		return choice
	}
	choose(`{"openai_max_context":131072,"openai_max_tokens":128}`)
	check(2000, "131072/2000/129072", true)
	choice := choose(`{"openai_max_context":8192,"openai_max_tokens":4000}`)
	check(4000, "65536/4000/61536", false)

	// Same card, provider and preset, but a new chat with no import marker.
	plain, err := lib.New(card, "", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = lib.SetPrompts(card, plain.ID, choice); err != nil {
		t.Fatal(err)
	}
	body := send(plain.ID)
	if body.MaxTokens == nil || *body.MaxTokens != 4000 || !slices.Contains(body.Messages, Message{"user", "我回来了 8192/4000/4192"}) {
		t.Fatal("overrode unrelated chat or preset")
	}
}
