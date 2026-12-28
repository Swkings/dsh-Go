package tavern

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestPackEventSettleDomains(t *testing.T) {
	packs := stateConfigPacks("a", "b")
	sources := []packDefinitionSource{eventPackSource(t, "a"), eventPackSource(t, "b")}
	c := composePackEvents(nil, packs, sources)
	first, second := c.handlers[0].wireName, c.handlers[2].wireName
	raw := json.RawMessage(`{"v":1,"future":9007199254740993,"bindings":{
        "a":{"installedPackId":"installed","onceEpoch":1,"rules":["rule"],"worldInfo":{"entries":{"book":{}}},"custom":null,
            "events":{"pendingPrompts":[{"id":"old","text":"never send"}],"extra":42}},
        "other":{"unrelated":true}
    }}`)
	before := bytes.Clone(raw)
	proposals := []eventProposal{
		{"raw", "run", "bell", ""},
		{"a|1", "run", first, `{"type":"prompt","text":"private-input"}`},
		{"b|1", "run", second, ""},
		{"a|2", "run", first, ""},
	}
	original := slices.Clone(proposals)
	result := c.settle(raw, proposals, "turn")
	if !result.valid || !result.exists || len(result.issues) > 0 || len(result.effects) != 5 ||
		result.receipts[0].(storyObject)["outcome"] != "no-handler" || !bytes.Equal(before, raw) || !slices.Equal(proposals, original) {
		t.Fatal("wrong proposal scope, count or mutated input")
	}
	rows := settleOutcomes(t, result, 1, "accepted", "accepted")
	settleOutcomes(t, result, 2, "accepted", "accepted")
	settleOutcomes(t, result, 3, "once-skipped", "accepted")
	if rows[0]["consumedOnce"] != true || rows[1]["sourceIndex"] != 1 || !stateEqual(rows[0]["executionSource"], c.handlers[0].source.identity()) {
		t.Fatal("private judgment lost provenance")
	}
	for i, raw := range result.effects {
		effect := raw.(storyObject)
		if (effect["type"] != "notice" && effect["type"] != "unlock") || effect["localId"] != effect["handlerId"] || effect["source"] != "directorEvent" ||
			!stateEqual(effect["executionSource"], c.handlers[[]int{0, 1, 2, 3, 1}[i]].source.identity()) ||
			bytes.Contains(encoded(effect), []byte("private-input")) {
			t.Fatal("effect scope or data", i)
		}
	}
	runtime := result.runtime.(storyObject)
	saved := encoded(runtime)
	if !bytes.Contains(saved, []byte("9007199254740993")) || bytes.Contains(saved, []byte("private-input")) {
		t.Fatal("lossy or unsafe ledger")
	}
	a := runtime["bindings"].(storyObject)["a"].(storyObject)
	events := a["events"].(storyObject)
	if !stateEqual(events["once"], []any{"private-first"}) || len(packRows(events["consumed"])) != 3 ||
		!stateEqual(events["extra"], 42) || !stateEqual(a["rules"], []any{"rule"}) ||
		!bytes.Contains(saved, []byte("never send")) || !bytes.Contains(saved, []byte("book")) ||
		!bytes.Contains(saved, []byte("unrelated")) {
		t.Fatal("changed independent pack domains")
	}
	result.effects[0].(storyObject)["text"] = "edited"
	recorded := rows[0]["actions"].([]any)[0].(storyObject)["effect"].(storyObject)
	if recorded["text"] != "private-notice" || c.handlers[0].actions[0].(storyObject)["executionSource"] != nil {
		t.Fatal("definition or audit mutated")
	}
	if sibling := c.settle(raw, proposals[1:2], "branch"); len(sibling.effects) != 2 || sibling.effects[0].(storyObject)["text"] != "private-notice" {
		t.Fatal("sibling inherited candidate")
	}
	packs[0].Bindings[0].PackRef.PackVersion = "v2"
	v2 := composePackEvents(nil, packs, sources)
	replay := v2.settle(saved, proposals[1:], "again")
	if len(replay.effects) != 0 || !stateEqual(replay.runtime, runtime) {
		t.Fatal("same ids repeated across versions")
	}
	settleOutcomes(t, replay, 0, "already-consumed", "already-consumed")
	next := v2.settle(saved, []eventProposal{{"new", "new-run", first, ""}}, "next")
	settleOutcomes(t, next, 0, "once-skipped", "accepted")
	packs[0].Bindings[0].OnceEpoch++
	reset := composePackEvents(nil, packs, sources)
	if stale := reset.settle(saved, proposals[1:2], "stale"); len(stale.effects) != 0 || !stateEqual(stale.runtime, runtime) {
		t.Fatal("old wire applied or reset consumption")
	}
	proposals[1].name = reset.handlers[0].wireName
	fresh := reset.settle(saved, proposals[1:2], "reset")
	settleOutcomes(t, fresh, 0, "accepted", "accepted")
	bindings := fresh.runtime.(storyObject)["bindings"].(storyObject)
	updated := bindings["a"].(storyObject)
	if _, kept := updated["custom"]; !kept || updated["onceEpoch"] != 2 || updated["rules"] != nil || updated["worldInfo"] != nil ||
		updated["events"].(storyObject)["pendingPrompts"] != nil || !stateEqual(bindings["b"], runtime["bindings"].(storyObject)["b"]) {
		t.Fatal("epoch rollover affected wrong domains")
	}
}

func TestPackEventSettleLedgerErrors(t *testing.T) {
	c := composePackEvents(nil, stateConfigPacks("a", "b"), []packDefinitionSource{eventPackSource(t, "a"), eventPackSource(t, "b")})
	ps := []eventProposal{{"a", "run", c.handlers[0].wireName, ""}, {"b", "run", c.handlers[2].wireName, ""}}
	for _, raw := range []string{`null`, `{"v":2,"bindings":{}}`, `{"v":1,"bindings":[]}`} {
		got := c.settle([]byte(raw), ps, "turn")
		if !got.valid || !got.exists || len(got.effects) > 0 || !stateEqual(got.runtime, storyJSON([]byte(raw))) ||
			got.issues[0].(storyObject)["code"] != "pack_runtime_shape" {
			t.Fatal("malformed carrier repaired")
		}
		settleOutcomes(t, got, 0, "runtime-error", "runtime-error")
	}
	for _, row := range []string{
		`{"installedPackId":"detached","onceEpoch":1}`,
		`{"installedPackId":"installed","onceEpoch":2}`,
		`{"installedPackId":"installed","onceEpoch":1,"events":{"once":["x","x"]}}`,
		`{"installedPackId":"installed","onceEpoch":1,"events":{"consumed":null}}`,
	} {
		raw := []byte(`{"v":1,"bindings":{"a":` + row + `}}`)
		got := c.settle(raw, ps, "turn")
		if !got.valid || len(got.effects) != 2 || len(got.issues) != 2 || !stateEqual(got.runtime.(storyObject)["bindings"].(storyObject)["a"], storyJSON([]byte(row))) {
			t.Fatal("bad binding crossed sources")
		}
		settleOutcomes(t, got, 0, "runtime-error", "runtime-error")
		settleOutcomes(t, got, 1, "accepted", "accepted")
	}
}

func TestPackEventSettleBatches(t *testing.T) {
	c := composePackEvents(nil, stateConfigPacks("a"), []packDefinitionSource{eventPackSource(t, "a")})
	p := eventProposal{"one", "run", c.handlers[0].wireName, ""}
	for _, ps := range [][]eventProposal{{p, p}, {p, {"other", "new-run", p.name, ""}}, make([]eventProposal, 33)} {
		got := c.settle(nil, ps, "turn")
		if got.valid || got.exists || len(got.effects) != 0 || len(got.issues) == 0 || got.receipts[0].(storyObject)["outcome"] != "rejected" {
			t.Fatal("bad proposal batch")
		}
	}
	if got := c.settle(nil, []eventProposal{p}, ""); got.valid || got.exists {
		t.Fatal("missing invocation")
	}
	if got := c.settle(nil, []eventProposal{{"one", "run", "bell", ""}}, "turn"); !got.valid || got.exists || got.runtime != nil {
		t.Fatal("raw name selected a pack handler")
	}
	c.handlers[0].name = strings.Repeat("界", 342)
	if got := c.settle(nil, []eventProposal{p}, "turn"); got.valid || got.exists {
		t.Fatal("local name byte limit bypassed")
	}
}

func TestPackEventSettleExactPairsAndLocalEffects(t *testing.T) {
	c := composePackEvents(nil, stateConfigPacks("a"), []packDefinitionSource{eventPackSource(t, "a")})
	h := c.handlers[0]
	h.id = "b|c"
	c.handlers = []packEventHandler{h}
	ps := []eventProposal{{"a", "run", h.wireName, ""}}
	parent := json.RawMessage(`{"v":1,"bindings":{"a":{"installedPackId":"installed","onceEpoch":1,
		"events":{"consumed":[{"eventId":"a|b","handlerId":"c","keep":true}]}}}}`)
	first := c.settle(parent, ps, "one")
	settleOutcomes(t, first, 0, "accepted")
	if !bytes.Contains(encoded(first.runtime), []byte(`"keep":true`)) {
		t.Fatal("historical metadata lost")
	}
	settleOutcomes(t, c.settle(encoded(first.runtime), ps, "two"), 0, "already-consumed")
	for _, action := range []storyObject{
		{"type": "state", "ops": []any{}},
		{"type": "prompt", "text": "private"},
		{"type": "event", "name": "bell", "data": nil},
		{"type": "unlock", "kind": "unknown", "id": "x"},
		{"type": "notice", "text": "private", "ops": []any{}},
	} {
		c.handlers[0].actions = []any{h.actions[0], action}
		if result := c.settle(nil, ps, "turn"); len(result.effects) != 0 || result.exists {
			t.Fatal("mixed or invalid handler partially executed")
		}
	}
}

func TestPackEventSettleBudgets(t *testing.T) {
	c := composePackEvents(nil, stateConfigPacks("a", "b"), []packDefinitionSource{eventPackSource(t, "a"), eventPackSource(t, "b")})
	a, b := c.handlers[0], c.handlers[2]
	ps := []eventProposal{{"one", "run", a.wireName, ""}, {"two", "run", b.wireName, ""}}
	c.handlers = []packEventHandler{a, b}
	base := c.settle(nil, ps, "turn")
	left, _ := directJSON(base.effects[0])
	right, _ := directJSON(base.effects[1])
	room := 256*1024 - len(left) - len(right) + len("private-notice")
	for _, tail := range []string{"", "界"} {
		c.handlers[1].actions = []any{storyObject{"type": "notice", "text": strings.Repeat("x", room) + tail}}
		got := c.settle(nil, ps, "turn")
		if tail == "" && len(got.effects) != 2 || tail != "" && (len(got.effects) != 1 || got.issues[0].(storyObject)["code"] != "card_event_effects_limit" || got.runtime.(storyObject)["bindings"].(storyObject)["b"] != nil) {
			t.Fatal("shared effect bytes")
		}
	}
	c.handlers = []packEventHandler{a, b}
	actions := make([]any, 256)
	for i := range actions {
		actions[i] = storyObject{"type": "notice", "text": strconv.Itoa(i)}
	}
	c.handlers[0].actions = actions
	limited := c.settle(nil, ps, "turn")
	if len(limited.effects) != 256 || limited.issues[0].(storyObject)["code"] != "card_event_actions_limit" {
		t.Fatal("shared action count")
	}
	c.handlers = nil
	for i := range 256 {
		h := a
		h.id = fmt.Sprint(i)
		c.handlers = append(c.handlers, h)
	}
	ps[1].name = a.wireName
	limited = c.settle(nil, ps, "turn")
	rows := settleOutcomes(t, limited, 1, "handler-limit")
	if rows[0]["skippedCount"] != 256 || len(limited.effects) != 256 {
		t.Fatal("judgment count reset")
	}
}
