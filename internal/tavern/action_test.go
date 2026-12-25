package tavern

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestManualMessageStages(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(`{"spec":"chara_card_v3","data":{"name":"Guide","description":"{{incvar::unused}}","extensions":{"regex_scripts":[
		{"findRegex":"ASK","replaceString":"{{user}}","placement":[1]},
		{"findRegex":"ASK","replaceString":"WRONG","placement":[3]}
	]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	id := card.ID
	chat, err := lib.New(id, "", `{"user_name":"Visitor","chat_metadata":{"narrator_name":"Voice"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = lib.SetPrompts(id, chat.ID, PromptChoice{Persona: Persona{Name: "Ada"}}); err != nil {
		t.Fatal(err)
	}
	got, err := lib.SendOnly(id, chat.ID, "  ASK {{incvar::n}} {{incglobalvar::g}}  ")
	if err != nil || len(got.Messages) != 1 || got.Messages[0] != (Message{"user", "  Ada 1 1  "}) || got.Branches[0].Speaker != "Ada" {
		t.Fatalf("user %+v, %v", got, err)
	}
	fresh := &Library{dir: lib.dir}
	got, err = fresh.Narrate(id, chat.ID, "\ufeff  ASK {{incvar::n}} {{getglobalvar::g}} {{getvar::unused}} \t", nil)
	if err != nil || got.Messages[1].Content != "ASK 2 1 " || !got.Branches[1].Narrator || got.Branches[1].Speaker != "Voice" {
		t.Fatalf("narrator %+v, %v", got, err)
	}
	blank := ""
	got, err = fresh.Narrate(id, chat.ID, "\u0085 ", &blank)
	if err != nil || got.Messages[2].Content != "\u0085" || got.Branches[2].Speaker != "" {
		t.Fatalf("override %+v, %v", got, err)
	}
	got, err = fresh.SendOnly(id, chat.ID, "{{setvar::x::1}}")
	if err != nil || len(got.Messages) != 4 || got.Messages[3].Content != "" {
		t.Fatalf("empty %+v, %v", got, err)
	}
	data, err := fresh.Export(id, chat.ID)
	if err != nil || !bytes.Contains(data, []byte(`"type":"narrator"`)) {
		t.Fatalf("export %s, %v", data, err)
	}
	for _, branch := range got.Branches {
		if _, err = fresh.ContinueReply(t.Context(), id, chat.ID, branch.Node, Channel{}, Channel{}, nil); !errors.Is(err, errNode) {
			t.Fatal(err)
		}
	}
}

func TestContinueReplySelectionAndFailure(t *testing.T) {
	l, card, chat := searchChat(t, `{"user_name":"Ada"}
{"name":"Guide","mes":"Old","swipes":["Old","Other"]}
{"name":"Ada","mes":"Later","is_user":true}`)
	target, alt := chat.Branches[0].Node, chat.Branches[0].Choices[1].Node
	if _, err := l.Change(card, chat.ID, alt, "select", ""); err != nil {
		t.Fatal(err)
	}
	ch, prompts, broken := worldModel(t)
	broken.Store(true)
	if _, err := l.ContinueReply(t.Context(), card, chat.ID, target, ch, Channel{}, nil); err == nil {
		t.Fatal("accepted failed turn")
	}
	<-prompts
	before, err := l.Open(card, chat.ID)
	if err != nil || len(before.Messages) != 1 || before.Branches[0].Node != alt {
		t.Fatal(before, err)
	}
	ch, requests := promptModel(t)
	got, err := l.ContinueReply(t.Context(), card, chat.ID, target, ch, Channel{}, nil)
	if err != nil || len(got.Messages) != 1 || got.Messages[0].Content != "Old next" || got.Branches[0].Node != target || len(got.Continuations) != 1 || got.Continuations[0].Node != chat.Branches[1].Node {
		t.Fatal(got, err)
	}
	rows := <-requests
	if !slices.Equal(rows[len(rows)-2:], []Message{{"assistant", "Old"}, {"system", defaultActions.ContinueNudge}}) || slices.Contains(rows, Message{"user", "Later"}) {
		t.Fatal(rows)
	}
	if _, err = l.Change(card, chat.ID, target, "edit", "Ends "); err != nil {
		t.Fatal(err)
	}
	got, err = l.ContinueReply(t.Context(), card, chat.ID, target, ch, Channel{}, nil)
	if err != nil || got.Messages[0].Content != "Ends next" {
		t.Fatal(got, err)
	}
	<-requests
}

func TestContinueReplyStreamAndPreset(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(`{"spec":"chara_card_v3","data":{"name":"Guide","first_mes":"First","extensions":{"regex_scripts":[
		{"findRegex":"^First~AB$","replaceString":"WRITE={{lastMessage}}","placement":[2]}
	]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := lib.New(card.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := lib.ImportPreset("Custom", []byte(`{"continue_postfix":"~","continue_nudge_prompt":"LAST={{lastChatMessage}}","prompts":[{"identifier":"main","content":"MODE={{lastGenerationType}}","injection_trigger":["continue"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = lib.SetPrompts(card.ID, chat.ID, PromptChoice{PresetID: p.ID}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Messages []Message }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !slices.Contains(req.Messages, Message{"system", "MODE=continue"}) || req.Messages[len(req.Messages)-1] != (Message{"system", "LAST=First~"}) {
			t.Errorf("request %+v, %v", req, err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"A\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"B\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	model := Channel{Endpoint: server.URL, Model: "local"}
	target := chat.Branches[0].Node
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if _, err = lib.ContinueReply(ctx, card.ID, chat.ID, target, model, Channel{}, func(string) { cancel() }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	var deltas []string
	got, err := lib.ContinueReply(t.Context(), card.ID, chat.ID, target, model, Channel{}, func(delta string) { deltas = append(deltas, delta) })
	if err != nil || !slices.Equal(deltas, []string{"~A", "B"}) || len(got.Messages) != 1 || got.Messages[0].Content != "WRITE=First~AB" {
		t.Fatal(got, deltas, err)
	}
}

func TestImpersonateDraft(t *testing.T) {
	l := Library{dir: t.TempDir()}
	card, err := l.Import([]byte(`{"spec":"chara_card_v3","data":{"name":"Guide","extensions":{"regex_scripts":[
		{"findRegex":"next","replaceString":"{{incvar::writes}}|{{lastUserMessage}}","placement":[1]},
		{"findRegex":"next","replaceString":"WRONG","placement":[2]}
	]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	ch, requests := promptModel(t)
	for _, history := range []string{`{"user_name":"Ada"}`, `{"user_name":"Ada"}
{"mes":"Hello {{user}}"}`} {
		chat, err := l.New(card.ID, "", history)
		if err != nil {
			t.Fatal(err)
		}
		draft, err := l.Impersonate(t.Context(), card.ID, chat.ID, ch, nil)
		if err != nil || draft != "1|next" {
			t.Fatal(draft, err)
		}
		rows := <-requests
		if !strings.Contains(rows[len(rows)-1].Content, "from the point of view of Ada") {
			t.Fatal(rows)
		}
		reopened := Library{dir: l.dir}
		got, err := reopened.Open(card.ID, chat.ID)
		if err != nil || !slices.Equal(got.Messages, chat.Messages) {
			t.Fatal(got, err)
		}
		got, err = reopened.SendOnly(card.ID, chat.ID, "{{getvar::writes}}")
		if err != nil || got.Messages[len(got.Messages)-1].Content != "1" {
			t.Fatal(got, err)
		}
	}
}

func TestGroupManualAndContinue(t *testing.T) {
	l, card, chat := groupTurnFixture(t, "manual")
	ch, requests := promptModel(t)
	if _, err := l.Impersonate(t.Context(), card, chat.ID, ch, nil); err == nil || err.Error() != "tavern/group-impersonate-unsupported" {
		t.Fatal(err)
	}
	if _, err := l.SendOnly(card, chat.ID, "Hello {{char}}"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Narrate(card, chat.ID, "  Aside  ", nil); err != nil {
		t.Fatal(err)
	}
	actor := chat.Group.Members[1].CharacterID
	first, err := l.GroupSend(t.Context(), card, chat.ID, "", actor, Channel{}, ch, func(GroupProgress) {})
	if err != nil || first.Messages[0].Content != "Hello Host" || first.Branches[1].Speaker != "System" {
		t.Fatal(first, err)
	}
	if rows := <-requests; !slices.Contains(rows, Message{"system", "Aside"}) {
		t.Fatal(rows)
	}
	node := first.Branches[2].Node
	got, err := l.ContinueReply(t.Context(), card, chat.ID, node, Channel{}, ch, nil)
	if err != nil || len(got.Messages) != 3 || got.Messages[2].Content != "next next" || got.Branches[2].SpeakerID != actor {
		t.Fatal(got, err)
	}
	if rows := <-requests; !slices.Contains(rows, Message{"assistant", "Beta: next"}) {
		t.Fatal(rows)
	}
}

func TestContinueReplyPrefill(t *testing.T) {
	l, card, chat := searchChat(t, `{"user_name":"Ada"}
{"mes":"Ends\n"}`)
	p, err := l.ImportPreset("Prefill", []byte(`{"continue_postfix":7,"continue_prefill":true,"continue_nudge_prompt":"SKIP"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.SetPrompts(card, chat.ID, PromptChoice{PresetID: p.ID}); err != nil {
		t.Fatal(err)
	}
	ch, requests := promptModel(t)
	got, err := l.ContinueReply(t.Context(), card, chat.ID, chat.Branches[0].Node, ch, Channel{}, nil)
	if err != nil || got.Messages[0].Content != "Ends\n7next" {
		t.Fatal(got, err)
	}
	rows := <-requests
	if rows[len(rows)-1] != (Message{"assistant", "Ends\n"}) {
		t.Fatal(rows)
	}
	target, err := endpoint("https://api.deepseek.com/v1")
	if err != nil {
		t.Fatal(err)
	}
	if body := encoded(requestMessages(target, rows)); !bytes.HasSuffix(body, []byte(`"prefix":true}]`)) || bytes.Count(body, []byte("prefix")) != 1 {
		t.Fatal(string(body))
	}
	if body := encoded(requestMessages(ch.Endpoint, rows)); bytes.Contains(body, []byte("prefix")) {
		t.Fatal(string(body))
	}
}
