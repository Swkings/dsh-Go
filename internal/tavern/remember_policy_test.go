package tavern

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestRememberPolicy(t *testing.T) {
	for raw, allowed := range map[string]bool{
		`{}`: true, `null`: false, `{"dshgo":{"v":1}}`: true, `{"dshgo":{"v":1.0}}`: false, `{"dshgo":{"v":null}}`: false,
		`{"dshgo":{"tools":1}}`: false, `{"dshgo":{"tools":{"remember":null}}}`: false,
		`{"dshgo":{"tools":{"roll":null,"remember":{"disabled":false}}}}`: true,
		`{"dshgo":{"tools":{"remember":{"disabled":"false"}}}}`:           false,
		`{"dshgo":{"director":{"secretSlots":[]}}}`:                       false,
	} {
		if cardAllowsTool(fields{"extensions": json.RawMessage(raw)}, "remember") != allowed {
			t.Error("wrong policy", raw)
		}
	}
	for _, veto := range []string{"host", "actor", "neither"} {
		t.Run(veto, func(t *testing.T) {
			raw := func(who string) string {
				if who == veto {
					return `{"name":"No","extensions":{"dshgo":{"tools":{"remember":{"disabled":true},"roll":{"disabled":true}}}}}`
				}
				return `{"name":"` + who + `"}`
			}
			l, card, _ := directorLibrary(t, raw("host"), "")
			actor, err := l.Import([]byte(raw("actor")))
			if err != nil {
				t.Fatal(err)
			}
			group := Group{Title: "Crew", Activation: "manual", MaxSpeakersPerTurn: 1, Members: []GroupMember{{CharacterID: actor.ID, ModelRole: "main"}}}
			chat, err := l.NewGroup(card, "Guest", group, false)
			if err != nil {
				t.Fatal(err)
			}
			if err = l.SetRemember(card, chat.ID, true, readRememberPanel(t, l, card, chat.ID).Revision); err != nil {
				t.Fatal(err)
			}
			if err = l.SetRolls(card, chat.ID, true, readRollPanel(t, l, card, chat.ID).Revision); err != nil {
				t.Fatal(err)
			}
			run, err := l.beginModelTurn(card, chat.ID)
			if err != nil {
				t.Fatal(err)
			}
			defer run.end()
			if ok, err := run.ordinaryPolicy(actor.ID); err != nil || ok.remember != (veto == "neither") || ok.roll != ok.remember {
				t.Fatal("group policy", ok, err)
			}
		})
	}
}

func TestRememberReadGrant(t *testing.T) {
	l, card, id := directorLibrary(t, rememberCard, "")
	if err := l.SetRemember(card, id, true, readRememberPanel(t, l, card, id).Revision); err != nil {
		t.Fatal(err)
	}
	step := 0
	rememberExchange(t, func(request string) (string, string) {
		if strings.Contains(request, "quiet lighthouse") != (step == 2) {
			t.Fatalf("wrong read grant for request %d", step)
		}
		if strings.Contains(request, `"name":"remember"`) != (step == 0) {
			t.Fatal("collection changed with read grant")
		}
		step++
		if step == 1 {
			return fmt.Sprintf(`{"choices":[{"message":{"content":"answer","tool_calls":[%s]},"finish_reason":"tool_calls"}]}`, memoryCall("note", rememberArgs)), "application/json"
		}
		return `{"choices":[{"message":{"content":"answer"},"finish_reason":"stop"}]}`, "application/json"
	})
	send := func() {
		t.Helper()
		if _, err := l.Generate(t.Context(), card, id, "harbor", Channel{Endpoint: "https://api.deepseek.com", Model: "test"}, Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
	}
	send()
	p := readRememberPanel(t, l, card, id)
	if len(p.Proposals) != 1 {
		t.Fatal("missing proposal")
	}
	if err := l.DecideRemember(card, id, p.Proposals[0].ID, "accept", p.Revision); err != nil {
		t.Fatal(err)
	}
	if err := l.SetRemember(card, id, false, readRememberPanel(t, l, card, id).Revision); err != nil {
		t.Fatal(err)
	}
	send()
	if _, err := l.SetDirectorMemory(card, id, true); err != nil {
		t.Fatal(err)
	}
	send()
	p = readRememberPanel(t, l, card, id)
	if len(p.Facts) != 1 {
		t.Fatal("missing accepted fact")
	}
	if err := l.DecideRemember(card, id, p.Facts[0].ID, "forget", p.Revision); err != nil {
		t.Fatal(err)
	}
	send()
}

func TestRememberFinalRequest(t *testing.T) {
	p := &stateTurn{remember: true}
	if p.authorize(map[string]any{}, true, []Message{{"assistant", "partial"}}) != nil || p.authorize(map[string]any{}, false, []Message{{"user", "turn"}}) != nil {
		t.Fatal("unauthorized offer")
	}
	calls := p.authorize(map[string]any{}, true, []Message{{"user", "turn"}})
	if calls == nil {
		t.Fatal("missing memory tool")
	}
	calls.observe([]byte(directMessage(stateWireCall("invented", stateWireArgs))), false)
	if calls.hasOperations() {
		t.Fatal("memory grant authorized state update")
	}
}
