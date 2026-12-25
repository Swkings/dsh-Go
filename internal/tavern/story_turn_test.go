package tavern

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

const storyCard = `{"spec":"chara_card_v3","data":{"name":"船长","first_mes":"天晴","extensions":{"dshgo":{"v":1,"story":{"acts":[{"id":"first","goal":"private goal","maxTurns":2},{"id":"second","when":true}]}}}}}`

func storyModel(t *testing.T, finish string) Channel {
	return directorMain(t, func(w http.ResponseWriter, messages []Message) {
		raw := string(encoded(messages))
		if strings.Contains(raw, "private goal") || strings.Contains(raw, "dshgoStoryRuntime") {
			t.Error("private progress leaked to main model")
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":"reply"},"finish_reason":%q}]}`, finish)
	})
}

func TestStoryTurnCommitAndBranch(t *testing.T) {
	l, card, id := directorLibrary(t, storyCard, "")
	state, err := l.SetDirector(card, id, true, 10)
	if err != nil || state.Story["initialized"] != false || state.Story["currentActId"] != "first" {
		t.Fatal("initial inspection", err, state)
	}
	helper := directorHelper(t, func(w http.ResponseWriter, _ *http.Request, in directorInput) {
		if in.Story["currentActId"] != "first" || in.Story["currentAct"].(map[string]any)["goal"] != "private goal" || strings.Contains(string(encoded(in)), "lastInvocationId") {
			t.Error("director did not receive clean story progress")
		}
		directorSuccess(w, "opening")
	})
	if _, err = l.RunDirector(t.Context(), card, id, helper); err != nil {
		t.Fatal(err)
	}
	send := func(finish string) DirectorState {
		t.Helper()
		if _, err := l.Generate(t.Context(), card, id, "sail", storyModel(t, finish), helper, func(string) {}); err != nil {
			t.Fatal(err)
		}
		return directorIdle(t, l, card, id)
	}
	if s := send("length"); s.Story["initialized"] != false {
		t.Fatal("truncated reply settled")
	}
	first := send("stop")
	if first.Story["currentActId"] != "first" || first.Stale || first.Story["initialized"] != true || fmt.Sprint(first.Story["actTurns"]) != "1" {
		t.Fatal(first)
	}
	second := send("stop")
	if second.Story["currentActId"] != "second" || !second.Stale || len(second.Story["effects"].([]any)) != 1 {
		t.Fatal(second)
	}
	blob, err := l.Export(card, id)
	if err != nil || !strings.Contains(string(blob), "dshgoStoryRuntime") || strings.Contains(string(blob), "private notes") {
		t.Fatal("missing portable progress or leaked director notes", err)
	}
	copyChat, err := l.New(card, "", string(blob))
	if err != nil {
		t.Fatal(err)
	}
	restored, err := l.Director(card, copyChat.ID)
	if err != nil || restored.Story["currentActId"] != "second" || restored.Enabled {
		t.Fatal(restored, err)
	}
	if _, err = l.Change(card, id, second.Story["nodeId"].(int), "branch", "alternative"); err != nil {
		t.Fatal(err)
	}
	branch := directorIdle(t, l, card, id)
	if branch.Story["currentActId"] != "first" || branch.Stale || fmt.Sprint(branch.Story["actTurns"]) != "1" {
		t.Fatal(branch)
	}
	if _, err = l.Change(card, id, second.Story["nodeId"].(int), "select", ""); err != nil {
		t.Fatal(err)
	}
	if s := send("stop"); s.Story["completed"] != true {
		t.Fatal(s)
	}
}

func TestStoryTurnStateAndReadOnlyInput(t *testing.T) {
	cardJSON := strings.Replace(storyCard, `"story":`, `"state":{"schema":{"type":"object","required":["ready"],"properties":{"ready":{"type":"boolean"}}}},"story":`, 1)
	cardJSON = strings.Replace(cardJSON, `"maxTurns":2`, `"when":{"var":"ready"}`, 1)
	for _, tt := range []struct {
		name, state string
		ok          bool
	}{
		{"condition", `"messageVariables":{"dshgo":{"ready":true}}`, true},
		{"wrong_type", `"messageVariables":{"dshgo":{"ready":"yes"}}`, false},
		{"macro_only", `"variables":{"ready":true}`, false},
		{"explicit_null", `"dshgoStoryRuntime":null,"messageVariables":{"dshgo":{"ready":true}}`, false},
		{"malformed_ledger", `"dshgoStateRuntime":{"version":1,"firedRules":null},"messageVariables":{"dshgo":{"ready":true}}`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			history := "{}\n" + `{"name":"A","mes":"hi","extra":{"dshgo":{"tavernState":{` + tt.state + `}}}}`
			l, card, id := directorLibrary(t, cardJSON, history)
			if _, err := l.SetDirector(card, id, true, 10); err != nil {
				t.Fatal(err)
			}
			if _, err := l.Generate(t.Context(), card, id, "sail", storyModel(t, "stop"), Channel{}, func(string) {}); err != nil {
				t.Fatal(err)
			}
			s := directorIdle(t, l, card, id)
			if tt.ok != (s.Story["currentActId"] == "second") || tt.ok != (len(s.Story["issues"].([]any)) == 0) {
				t.Fatal(s.Story)
			}
		})
	}
}
