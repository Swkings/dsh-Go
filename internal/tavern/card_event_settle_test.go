package tavern

import (
	"slices"
	"testing"
)

// Counterparts of packages/dsh_tavern/test/t18_card_events_test.dart.
func settleRegistry(t *testing.T, rules string) eventDefinition {
	t.Helper()
	d := parseEventDefinition(storyFixture(t, `{"v":1,"rules":[`+rules+`]}`), 1)
	if !d.executable || len(d.issues) != 0 {
		t.Fatal(d.issues)
	}
	return d
}

func settleOutcomes(t *testing.T, r eventResult, i int, want ...string) []storyObject {
	t.Helper()
	rows := stateRows(r.receipts[i].(storyObject)["handlers"].([]any))
	var outcomes []string
	for _, row := range rows {
		outcomes = append(outcomes, row["outcome"].(string))
	}
	if !slices.Equal(outcomes, want) {
		t.Fatal(outcomes, want)
	}
	return rows
}

func TestCardEventSettleLiteralEffectsAndBranches(t *testing.T) {
	d := settleRegistry(t, `
		{"id":"b|c","name":" go ","when":true,"once":true,"do":[
			{"type":"prompt","text":"{{user}}"},
			{"type":"event","name":" go ","data":{"literal":1}}]},
		{"id":"repeat","name":" go ","when":true,"do":[{"type":"unlock","kind":"ending","id":"end"}]}`)
	parent := storyFixture(t, `{"version":1,"opaque":[1],"consumed":[{"eventId":"a|b","handlerId":"c","old":true}],
		"firedHandlers":["removed"],"pendingPrompts":[{"id":"earlier","text":"keep","extra":true}]}`)
	original := storyCopy(parent)
	ps := []eventProposal{{"x", "run", "go", ""}, {"a", "run", " go ", `{"ops":[]} {{literal}}`}, {"b", "run", " go ", ""}}
	first := settleEvents(d, parent, true, ps, "turn", nil, nil, false)
	if !first.valid || !first.exists || len(first.effects) != 4 || first.receipts[0].(storyObject)["outcome"] != "no-handler" {
		t.Fatal(first)
	}
	both := settleOutcomes(t, first, 1, "accepted", "accepted")
	settleOutcomes(t, first, 2, "once-skipped", "accepted")
	receipt := first.receipts[1].(storyObject)
	if receipt["data"] != ps[1].data || receipt["capabilityFingerprint"] != d.fingerprint || receipt["invocationId"] != "turn" {
		t.Fatal("lost proposal provenance")
	}
	ledger := first.runtime.(storyObject)
	if !stateEqual(parent, original) || !stateEqual(ledger["pendingPrompts"], parent["pendingPrompts"]) ||
		!stateEqual(ledger["firedHandlers"], []any{"removed", "b|c"}) || len(ledger["consumed"].([]any)) != 4 {
		t.Fatal(ledger)
	}
	if first.effects[0].(storyObject)["text"] != "{{user}}" || first.effects[2].(storyObject)["id"] != "end" ||
		first.effects[2].(storyObject)["effectId"] != nil || first.effects[1].(storyObject)["source"] != "directorEvent" {
		t.Fatal(first.effects)
	}
	// Host-assigned ids and edits to one branch must not leak into the
	// action audit, the definition or another branch.
	first.effects[1].(storyObject)["data"].(storyObject)["literal"] = 2
	recorded := both[0]["actions"].([]any)[1].(storyObject)["effect"].(storyObject)
	if !stateEqual(recorded["data"], storyObject{"literal": 1}) {
		t.Fatal("changed action audit")
	}
	child := settleEvents(d, ledger, true, ps[1:], "next", nil, nil, false)
	if len(child.effects) != 0 || !stateEqual(ledger, child.runtime) || child.receipts[0].(storyObject)["outcome"] != "already-consumed" {
		t.Fatal(child)
	}
	settleOutcomes(t, child, 0, "already-consumed", "already-consumed")
	sibling := settleEvents(d, parent, true, ps[1:2], "branch", nil, nil, false)
	if len(sibling.effects) != 3 || !stateEqual(sibling.effects[1], recorded) {
		t.Fatal("previous branch modified the definition")
	}
}

func TestCardEventSettleEffectsOnlyAndGuards(t *testing.T) {
	d := settleRegistry(t, `
		{"id":"mixed","name":"go","when":true,"do":[{"type":"notice","text":"never"},{"type":"state","ops":[]}]},
		{"id":"skip","name":"go","when":false,"do":[]},
		{"id":"error","name":"go","when":{"/":[1,0]},"do":[]},
		{"id":"missing","name":"go","when":true,"expect":[{"path":"/a~1b/~0key","exists":false}],"do":[]},
		{"id":"match","name":"go","when":{"==":[{"var":"n"},1]},"expect":[
			{"path":"/a~1b/~0key","exists":true,"value":null},{"path":"/absent","exists":false},{"path":"/n","exists":true,"value":1.0}],
			"do":[{"type":"notice","text":"yes"}]}`)
	p := []eventProposal{{"one", "run", "go", ""}}
	condition := storyObject{"a/b": storyObject{"~key": nil}, "n": 1}
	r := settleEvents(d, nil, false, p, "turn", nil, condition, true)
	rows := settleOutcomes(t, r, 0, "state-not-authorized", "not-matched", "condition-error", "precondition-failed", "accepted")
	if !r.valid || len(r.issues) != 1 || r.issues[0].(storyObject)["code"] != "logic_result" ||
		r.receipts[0].(storyObject)["outcome"] != "partial" || len(r.effects) != 1 || r.effects[0].(storyObject)["text"] != "yes" {
		t.Fatal(r)
	}
	expect := stateRows(rows[4]["expect"].([]any))
	if _, present := expect[0]["actualValue"]; !present || expect[0]["path"] != "/a~1b/~0key" {
		t.Fatal(expect)
	}
	if _, present := expect[1]["actualValue"]; present || expect[1]["actualExists"] != false {
		t.Fatal(expect)
	}
	null := settleRegistry(t, `{"id":"null","name":"go","when":{"===":[{"var":""},null]},
		"expect":[{"path":"","exists":true,"value":null}],"do":[{"type":"notice","text":"yes"}]}`)
	settleOutcomes(t, settleEvents(null, nil, false, p, "turn", nil, nil, false), 0, "accepted")
}

func TestCardEventSettleOrderedStateAndPermissions(t *testing.T) {
	def := storyFixture(t, `{"schema":{"type":"object","properties":{
		"n":{"type":"integer","default":0,"x-dsh-step":3},
		"double":{"type":"integer","x-dsh-derive":{"*":[{"var":"n"},2]}},
		"secret":{"type":"integer","default":0,"x-dsh-hidden":true,"x-dsh-by":["rules"]},
		"manual":{"type":"integer","default":0,"x-dsh-by":["user"]}}},
		"rules":[{"id":"ordinary","when":true,"do":[{"type":"state","ops":[{"op":"add","path":"/n","value":1,"why":"ordinary"}]}]}]}`)
	s := startStateSession(def, nil, false, nil, false)
	s.plan = stateModelPlan(s.root, s.Value, s.ValueExists)
	s.apply([]any{
		storyObject{"op": "set", "path": "/secret", "value": 1, "why": "refused"},
		storyObject{"op": "add", "path": "/n", "value": 1, "why": "model"},
	}, "model", "call")
	if !s.finish(true).Applied || s.Receipts[0].(storyObject)["accepted"] != false {
		t.Fatal(s.stateResult)
	}
	d := settleRegistry(t, `
		{"id":"mix","name":"go","once":true,"when":{"==":[{"var":"double"},4]},"do":[
			{"type":"state","ops":[{"op":"add","path":"/n","value":5,"from":-1,"why":"clamp"},
				{"op":"set","path":"/secret","value":7,"why":"rules"},{"op":"set","path":"/manual","value":7,"why":"refused"}]},
			{"type":"notice","text":"after rejection"}]},
		{"id":"later","name":"go","when":{"==":[{"var":"double"},6]},"do":[{"type":"notice","text":"final"}]},
		{"id":"blocked","name":"go","when":true,"do":[{"type":"state","ops":[
			{"op":"set","path":"","value":{"n":3,"double":6,"secret":7,"manual":1},"why":"forbidden"}]}]},
		{"id":"empty","name":"go","when":true,"do":[]},
		{"id":"noop","name":"go","when":true,"once":true,"do":[{"type":"state","ops":[{"op":"set","path":"/n","value":3,"why":"same"}]}]}`)
	ps := []eventProposal{{"one", "run", "go", ""}}
	blocked := settleEvents(d, nil, false, ps, "turn", s, nil, false)
	settleOutcomes(t, blocked, 0, "state-not-authorized", "not-matched", "state-not-authorized", "all-rejected", "state-not-authorized")
	if blocked.exists || len(s.Effects) != 0 {
		t.Fatal("unauthorized handler ran")
	}
	r := settleEvents(d, nil, false, ps, "turn", s, nil, true)
	rows := settleOutcomes(t, r, 0, "partial", "accepted", "all-rejected", "all-rejected", "accepted")
	if !stateEqual(s.Value, storyObject{"n": 3, "double": 6, "secret": 7, "manual": 0}) || len(r.effects) != 2 ||
		!stateEqual(s.Effects, r.effects) || !stateEqual(r.runtime.(storyObject)["firedHandlers"], []any{"mix", "noop"}) {
		t.Fatal(s.Value, r)
	}
	action := rows[0]["actions"].([]any)[0].(storyObject)
	first := action["receipts"].([]any)[0].(storyObject)
	if action["acceptedCount"] != 2 || action["rejectedCount"] != 1 || first["actor"] != "rules" ||
		first["source"] != "directorEvent:mix" || first["conflict"] == nil || len(first["clamps"].([]any)) != 1 {
		t.Fatal(action)
	}
}
