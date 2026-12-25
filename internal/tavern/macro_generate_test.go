package tavern

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// Uses the real model request encoder. Stored messages, card fields and
// lorebook outlets become available at different stages of a turn.
func TestMacroGenerate(t *testing.T) {
	const source = `{
		"spec":"chara_card_v3","data":{
			"name":"Guide","nickname":"Nick","first_mes":"<bot> meets <USER> {{if user}}here{{/if}}",
			"alternate_greetings":["Welcome {{user}}"],"description":"a {{char}}","personality":"P",
			"creator_notes":"maker","character_version":"V","extensions":{"depth_prompt":{"prompt":"depth"}},
			"system_prompt":"{{original}} | {{original}} | {{model}} | {{lastGenerationType}} | {{lastUserMessage}} | {{lastCharMessage}} | {{lastMessageId}} | {{outlet::port}} | {{creatorNotes}} {{charDepthPrompt}} {{version}}",
			"post_history_instructions":"After {{lastMessage}}",
			"character_book":{"entries":[
				{"enabled":true,"keys":["signal {{user}}"],"content":"{{reverse::{{char}}}} {{greeting::1}}","extensions":{"position":7,"outlet_name":"port"}},
				{"enabled":true,"keys":["signal {{user}}"],"content":"BEACON {{lastMessage}}:{{model}}"}
			]}
		}
	}`
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := lib.New(card.ID, "U", "")
	if err != nil {
		t.Fatal(err)
	}
	if chat.Messages[0].Content != "Nick meets U here" {
		t.Fatal(chat.Messages)
	}
	prompts := make(chan []Message, 1)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Messages []Message }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		prompts <- body.Messages
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"A {{user}}"}}]}`)
	}))
	defer model.Close()
	channel := Channel{Model: "local", Endpoint: model.URL}
	turn, err := lib.Generate(t.Context(), card.ID, chat.ID, "signal {{user}} {{lastMessage}}:{{maxPrompt}}", channel, Channel{}, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	expanded := "signal U Nick meets U here:3795"
	if turn.Messages[1].Content != expanded || turn.Messages[2].Content != "A {{user}}" {
		t.Fatal(turn.Messages)
	}
	check := func(kind string) {
		t.Helper()
		body := <-prompts
		if len(body) != 4 {
			t.Fatal(body)
		}
		for _, fragment := range []string{
			"Write Nick's next reply in a roleplay with U. |  | local | " + kind + " | " + expanded + " | Nick meets U here | 1 | kciN Welcome U | maker depth V",
			"BEACON " + expanded + ":local",
		} {
			if !strings.Contains(body[0].Content, fragment) {
				t.Fatalf("missing %q in %q", fragment, body[0].Content)
			}
		}
		if body[2].Content != expanded || body[3].Content != "After "+expanded {
			t.Fatal(body)
		}
	}
	check("normal")
	if _, err = lib.Regenerate(t.Context(), card.ID, chat.ID, turn.Branches[2].Node, channel, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	check("regenerate")
	if _, err = lib.Generate(t.Context(), card.ID, chat.ID, "swipes={{currentSwipeId}}/{{lastSwipeId}} {{lastMessage}}", channel, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if body := <-prompts; !slices.Contains(body, Message{"user", "swipes=2/2 A {{user}}"}) {
		t.Fatal("inactive branch or repeated expansion", body)
	}
	if data, _, err := lib.ExportCard(card.ID, true); err != nil || !bytes.Equal(data, []byte(source)) {
		t.Fatal("macro expansion changed original data", err)
	}
}

func TestMacroHistoryVisibility(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(`{"name":"Legacy","system_prompt":"{{lastMessage}}:{{lastCharMessage}}:{{lastUserMessage}}"}`))
	if err != nil {
		t.Fatal(err)
	}
	const original = `{"user_name":"Guest"}
{"name":"Legacy","mes":"Visible"}
{"name":"Legacy","mes":"private","is_system":true}
`
	chat, err := lib.New(card.ID, "", original)
	if err != nil {
		t.Fatal(err)
	}
	model, prompts, _ := worldModel(t)
	if _, err = lib.Generate(t.Context(), card.ID, chat.ID, "{{lastMessage}}", model, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if got := <-prompts; got != "Visible:Visible:Visible" {
		t.Fatal("hidden history reached prompt", got)
	}
	if raw, err := lib.Original(card.ID, chat.ID); err != nil || string(raw) != original {
		t.Fatal("modified original history")
	}
}
