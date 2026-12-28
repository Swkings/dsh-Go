package tavern

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

func TestCardEventSettleRejectsWholeBatch(t *testing.T) {
	d := settleRegistry(t, `{"id":"h","name":"go","when":true,"do":[{"type":"notice","text":"ok"}]}`)
	one := eventProposal{"first", "run", "go", ""}
	batch := func(n int, data string) []eventProposal {
		items := make([]eventProposal, n)
		for i := range items {
			items[i] = eventProposal{strconv.Itoa(i), "run", "go", data}
		}
		return items
	}
	valid := []eventProposal{one}
	for _, test := range []struct {
		code string
		ps   []eventProposal
	}{
		{"card_event_proposal", []eventProposal{one, one}},
		{"card_event_proposal", []eventProposal{one, {"", "run", "go", ""}}},
		{"card_event_proposal", []eventProposal{one, {"two", "run", "", ""}}},
		{"card_event_proposal", []eventProposal{{"two", "", "go", ""}}},
		{"card_event_proposal", []eventProposal{one, {"two", "run", strings.Repeat("界", 342), ""}}},
		{"card_event_proposal", []eventProposal{one, {"two", "run", "go", strings.Repeat("界", 5462)}}},
		{"card_event_proposal_runs", []eventProposal{one, {"two", "other", "go", ""}}},
		{"card_event_proposals_limit", batch(33, "")},
		{"card_event_proposals_size", batch(16, strings.Repeat("x", 16*1024))},
	} {
		r := settleEvents(d, nil, false, test.ps, "turn", nil, nil, false)
		if r.valid || r.exists || len(r.effects) != 0 || r.issues[0].(storyObject)["code"] != test.code ||
			r.receipts[0].(storyObject)["outcome"] != "rejected" {
			t.Fatal(test.code)
		}
		if len(test.ps) > 32 && (len(r.receipts) != 1 || r.receipts[0].(storyObject)["proposalCount"] != len(test.ps)) {
			t.Fatal("oversized input did not use one rejection")
		}
	}
	if r := settleEvents(d, nil, false, batch(32, ""), "turn", nil, nil, false); !r.valid || len(r.effects) != 32 {
		t.Fatal("rejected exact count")
	}
	for _, r := range []eventResult{
		settleEvents(d, nil, false, valid, "", nil, nil, false),
		settleEvents(d, nil, false, valid, "turn", nil, math.Inf(1), false),
		settleEvents(parseEventDefinition(false, 1), nil, false, valid, "turn", nil, nil, false),
	} {
		if r.valid || r.exists || len(r.effects) != 0 || len(r.issues) == 0 {
			t.Fatal(r)
		}
	}
	ledger := storyObject{"version": 2, "opaque": 1}
	r := settleEvents(d, ledger, true, valid, "turn", nil, nil, false)
	if r.valid || !r.exists || !stateEqual(r.runtime, ledger) || len(r.effects) != 0 {
		t.Fatal("invalid ledger changed")
	}
}

func TestCardEventSettleHandlerAndEffectLimits(t *testing.T) {
	ps := []eventProposal{{"one", "run", "go", ""}, {"two", "run", "go", ""}}
	handlers := make([]eventHandler, 256)
	for i := range handlers {
		handlers[i] = eventHandler{id: strconv.Itoa(i), name: "go", when: false}
	}
	r := settleEvents(eventDefinition{defined: true, executable: true, handlers: handlers}, nil, false, ps, "turn", nil, nil, false)
	limit := settleOutcomes(t, r, 1, "handler-limit")
	if r.exists || len(r.receipts[0].(storyObject)["handlers"].([]any)) != 256 || limit[0]["skippedCount"] != 256 {
		t.Fatal("false conditions did not count towards the handler budget")
	}
	d := settleRegistry(t, `{"id":"h","name":"go","when":true,"do":[{"type":"notice","text":""}]}`)
	base := settleEvents(d, nil, false, ps[:1], "turn", nil, nil, false)
	wire, _ := directJSON(base.effects[0])
	room := 256*1024 - len(wire)
	for _, suffix := range []string{"", "界"} {
		text := strings.Repeat("x", room) + suffix
		def := settleRegistry(t, `{"id":"h","name":"go","when":true,"do":[{"type":"notice","text":"`+text+`"}]}`)
		got := settleEvents(def, nil, false, ps[:1], "turn", nil, nil, false)
		if suffix == "" && len(got.effects) != 1 || suffix != "" && (got.exists || got.issues[0].(storyObject)["code"] != "card_event_effects_limit") {
			t.Fatal("wrong effect byte boundary")
		}
	}
}

func TestCardEventSettleSharedLimits(t *testing.T) {
	ps := []eventProposal{{"one", "run", "go", ""}}
	session := func(ordinary []any) *stateSession {
		def := storyFixture(t, `{"schema":{"type":"object","properties":{"n":{"type":"integer","default":0}}}}`)
		def["rules"] = []any{storyObject{"id": "ordinary", "when": true, "do": ordinary}}
		return startStateSession(def, nil, false, nil, false)
	}
	t.Run("operations", func(t *testing.T) {
		op := storyObject{"op": "add", "path": "/n", "value": 1, "why": "fixed"}
		s := session([]any{storyObject{"type": "state", "ops": []any{op}}})
		s.plan = stateModelPlan(s.root, s.Value, s.ValueExists)
		for range 254 {
			s.apply([]any{op}, "model", "call")
		}
		s.finish(true)
		d := settleRegistry(t, `{"id":"h","name":"go","when":true,"once":true,"do":[{"type":"state","ops":[
			{"op":"add","path":"/n","value":1,"why":"last"},null,null]}]}`)
		r := settleEvents(d, nil, false, ps, "turn", s, nil, true)
		h := settleOutcomes(t, r, 0, "partial")[0]
		a := h["actions"].([]any)[0].(storyObject)
		if !stateEqual(s.Value, storyObject{"n": 256}) || a["acceptedCount"] != 1 || a["rejectedCount"] != 2 ||
			h["consumedOnce"] != true || r.issues[0].(storyObject)["code"] != "operations_limit" {
			t.Fatal(h)
		}
	})
	t.Run("actions", func(t *testing.T) {
		ordinary := make([]any, 255)
		for i := range ordinary {
			ordinary[i] = storyObject{"type": "notice", "text": "ordinary"}
		}
		s := session(ordinary)
		s.finish(true)
		d := settleRegistry(t, `{"id":"h","name":"go","when":true,"once":true,"do":[
			{"type":"notice","text":"last"},{"type":"notice","text":"never"}]}`)
		r := settleEvents(d, nil, false, ps, "turn", s, nil, true)
		h := settleOutcomes(t, r, 0, "partial")[0]
		a := h["actions"].([]any)[0].(storyObject)
		if len(s.Effects) != 256 || len(r.effects) != 1 || a["stateEffectIndex"] != 255 || a["effectIndex"] != 0 ||
			h["consumedOnce"] != true || r.issues[0].(storyObject)["code"] != "card_event_actions_limit" {
			t.Fatal(h)
		}
	})
	t.Run("effects", func(t *testing.T) {
		s := session([]any{storyObject{"type": "notice", "text": strings.Repeat("x", 200*1024)}})
		s.finish(true)
		d := settleRegistry(t, `{"id":"h","name":"go","when":true,"do":[
			{"type":"notice","text":"`+strings.Repeat("x", 100*1024)+`"},
			{"type":"state","ops":[{"op":"set","path":"/n","value":1,"why":"never"}]}]},
			{"id":"after","name":"go","when":true,"do":[{"type":"notice","text":"never"}]}`)
		r := settleEvents(d, nil, false, ps, "turn", s, nil, true)
		if !s.ruleLimit || !stateEqual(s.Value, storyObject{"n": 0}) || len(s.Effects) != 1 || len(r.effects) != 0 || r.exists ||
			r.issues[0].(storyObject)["code"] != "card_event_effects_limit" || r.issues[1].(storyObject)["code"] != "card_event_actions_limit" {
			t.Fatal("shared byte budget was reset")
		}
	})
}
