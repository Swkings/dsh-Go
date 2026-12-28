package tavern

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestStatePromptDelivery(t *testing.T) {
	const literal = "wait {{incglobalvar::secret}}"
	data := strings.Replace(counterCard, "next chapter", literal, 1)
	data = strings.Replace(data, `"schema":`, `"role":"assistant","summary":"level {{state:/count}} {{user}}","schema":`, 1)
	l, card, id := directorLibrary(t, data, "")
	v := stateRead(t, l, card, id)
	updated, err := l.SetStateValue(card, id, v.Revision, "/count", "4")
	if err != nil || !updated.Applied {
		t.Fatal(err)
	}
	send := func(finish string, summary, pending bool) {
		t.Helper()
		channel := directorMain(t, func(w http.ResponseWriter, messages []Message) {
			body := string(encoded(messages))
			if strings.Contains(body, "quiet") || strings.Contains(body, "private") || strings.Contains(body, "stateDefinition") ||
				slices.Contains(messages, Message{"assistant", "level 4 {{user}}"}) != summary ||
				slices.Contains(messages, Message{"system", literal}) != pending {
				t.Error("unexpected projection", messages)
			}
			if pending && !slices.Equal(messages[len(messages)-3:], []Message{{"assistant", "level 4 {{user}}"}, {"system", literal}, {"user", "hi"}}) {
				t.Error("wrong order", messages)
			}
			fmt.Fprintf(w, `{"choices":[{"message":{"content":"answer"},"finish_reason":%q}]}`, finish)
		})
		if _, err := l.Generate(t.Context(), card, id, "hi", channel, Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
	}
	switchState := func(enabled bool) {
		t.Helper()
		if _, err := l.SetStateEnabled(card, id, stateRead(t, l, card, id).Revision, enabled); err != nil {
			t.Fatal(err)
		}
	}
	switchState(false)
	send("stop", false, false)
	switchState(true)
	send("length", true, true)
	send("stop", true, true)
	send("stop", true, false)
	if globals, err := l.globalVars(); err != nil || len(globals) != 0 {
		t.Fatal("literal injection expanded macros")
	}
}

func TestStatePromptPresetBudgetAndProvenance(t *testing.T) {
	const pending = `{"version":1,"pendingPrompts":[
	{"id":"chatHistory","text":"{{incvar::x}}","executionSource":{"kind":"legacy"}},
	{"id":"other","text":"blocked","executionSource":{"kind":"pack"}},
	{"id":"bad","text":"unknown","executionSource":null}]}`
	history := "{}\n" + `{"mes":"old","extra":{"dshgo":{"tavernState":{"dshgoStateRuntime":` + strings.ReplaceAll(pending, "\n", "") + `}}}}`
	l, card, id := directorLibrary(t, stateTurnCard, history)
	run, err := l.beginModelTurn(card, id)
	if err != nil {
		t.Fatal(err)
	}
	defer run.end()
	if p, err := run.prepareState("impersonate"); err != nil || p != nil {
		t.Fatal("impersonation", err)
	}
	for _, limit := range []int{0, 1, 2} {
		p, err := run.prepareState("normal")
		if err != nil || p == nil {
			t.Fatal(err)
		}
		m := newMacros(macroCard{}, "player")
		m.stateTurn = p
		rows := []Message{{"assistant", "then"}, {"user", "now"}}
		summary := Message{"system", `{"day":1}`}
		prompt := Message{"system", "{{incvar::x}}"}
		m.preset = &promptPreset{Context: 3 + promptCost(rows[0]) + promptCost(rows[1]) + promptCost(summary), Slots: []promptSlot{{ID: "chatHistory", Depth: -1}}}
		want := []Message{rows[0], summary, rows[1]}
		switch limit {
		case 0:
			m.preset.Slots = nil
			want = nil
		case 2:
			m.preset.Context += promptCost(prompt)
			want = slices.Insert(want, 2, prompt)
		}
		got, err := m.assemble(Chat{Messages: rows}, worldInput{}, worldSections{})
		if err != nil || !slices.Equal(got, want) || len(m.local) != 0 {
			t.Fatal(limit, got, err)
		}
		leaf := node{Row: fields{}}
		if err = p.settle(tree{{}, leaf}, 1, true); err != nil {
			t.Fatal(err)
		}
		ledger := storyJSON(leaf.macroState()["dshgoStateRuntime"]).(storyObject)
		left := ledger["pendingPrompts"].([]any)
		if len(left) != map[bool]int{true: 2, false: 3}[limit == 2] || left[len(left)-1].(storyObject)["id"] != "bad" {
			t.Fatal(limit, left)
		}
	}
}

func TestStatePromptProtectedBranches(t *testing.T) {
	for _, raw := range []string{`"dshgoStateRuntime":null`, `"dshgoSecretRuntime":{}`, `"messageVariables":null`, `"dshgoPackDefinitionConfigId":"old"`} {
		history := "{}\n" + `{"mes":"hi","extra":{"dshgo":{"tavernState":{` + raw + `}}}}` + "\n" + `{"mes":"child"}`
		l, card, id := directorLibrary(t, stateTurnCard, history)
		run, err := l.beginModelTurn(card, id)
		if err != nil {
			t.Fatal(err)
		}
		p, err := run.prepareState("normal")
		run.end()
		if err != nil || p != nil {
			t.Fatal(raw, err)
		}
	}
}
