package tavern

import (
	"encoding/json"
	"math"
	"slices"
	"testing"
)

func sessionHas(result stateResult, code string) bool {
	return slices.ContainsFunc(result.Issues, func(v any) bool { return v.(storyObject)["code"] == code })
}

func TestStateSessionManualEdit(t *testing.T) {
	def := storyFixture(t, `{
  "schema":{"type":"object","properties":{
    "score":{"type":"integer","default":0,"x-dsh-step":4},
    "double":{"type":"integer","x-dsh-derive":{"*":[{"var":"score"},2]}},
    "private":{"type":"integer","x-dsh-by":["user"]}
  }},
  "rules":[{"id":"up","when":true,"once":true,"do":[
    {"type":"state","ops":[
      {"op":"add","path":"/score","value":100,"why":"rule"},
      {"op":"set","path":"/private","value":7,"why":"must fail"}
    ]},
    {"type":"prompt","text":"{{user}} literal"},
    {"type":"notice","text":"done"},
    {"type":"event","name":"arrive","data":null},
    {"type":"unlock","kind":"achievement","id":"star","title":"first"}
  ]}]
 }`)
	preview := applyState(def, nil, false, nil, false, nil, "user")
	if !preview.Valid || !preview.Initialized || preview.Applied || preview.RuntimeExists || len(preview.Effects) != 0 || !stateEqual(preview.Value, storyObject{"score": 0, "double": 0}) {
		t.Fatal(preview)
	}
	bad := storyObject{"op": "set", "path": "/double", "value": 3, "why": "edit"}
	rejected := applyState(def, nil, false, nil, false, []any{bad}, "user")
	if rejected.Applied || !rejected.Valid || rejected.RuntimeExists || len(rejected.Receipts) != 1 || !sessionHas(rejected, "derived") {
		t.Fatal(rejected)
	}
	ledger := storyFixture(t, `{"version":1,"firedRules":["id:old"],"pendingPrompts":[{"id":"p","text":"kept"}],"future":true}`)
	original := storyCopy(ledger)
	change := storyObject{"op": "set", "path": "/score", "value": 3, "why": "edit", "from": -1}
	first := applyState(def, preview.Value, true, ledger, true, []any{change}, "user")
	if !first.Valid || !first.Applied || !first.Changed || first.Initialized || !sessionHas(first, "permission") || !stateEqual(first.Value, storyObject{"score": 4, "double": 8}) {
		t.Fatal(first)
	}
	if !stateEqual(ledger, original) || !stateEqual(preview.Value, storyObject{"score": 0, "double": 0}) || !stateEqual(first.Runtime, storyFixture(t, `{"version":1,"firedRules":["id:old","id:up"],"pendingPrompts":[{"id":"p","text":"kept"}],"future":true}`)) {
		t.Fatal("ledger or baseline", ledger, preview.Value, first.Runtime)
	}
	if len(first.Changes) != 2 || len(first.Receipts) != 4 || first.Receipts[0].(storyObject)["conflict"] == nil ||
		first.Receipts[1].(storyObject)["consumedOnce"] != true || len(first.Receipts[2].(storyObject)["clamps"].([]any)) != 1 ||
		first.Receipts[3].(storyObject)["accepted"] != false {
		t.Fatal(first.Receipts)
	}
	for _, raw := range first.Changes {
		row := raw.(storyObject)
		if row["actor"] != "rules" || row["why"] != map[string]string{"/score": "rule", "/double": "derive"}[row["path"].(string)] {
			t.Fatal(row)
		}
	}
	if len(first.Effects) != 4 || first.Effects[0].(storyObject)["text"] != "{{user}} literal" || first.Effects[2].(storyObject)["source"] != "rules" || first.Effects[3].(storyObject)["ruleId"] != "id:up" {
		t.Fatal(first.Effects)
	}
	again := applyState(def, first.Value, true, first.Runtime, true, nil, "model")
	if !again.Applied || again.Changed || len(again.Effects) != 0 || again.Receipts[0].(storyObject)["status"] != "once_skipped" {
		t.Fatal(again)
	}
}

func TestStateSessionPreservesBadLedger(t *testing.T) {
	def := storyFixture(t, `{"schema":{"type":"integer","default":0},"rules":[{"when":true,"do":[{"type":"notice","text":"no"}]}]}`)
	for _, raw := range []string{`null`, `{"version":2}`, `{"version":1,"firedRules":null}`, `{"version":1,"firedRules":[9]}`, `{"version":1,"pendingPrompts":null}`, `{"version":1,"pendingPrompts":[{"id":"p","text":"one"},{"id":"p","text":"two"}]}`} {
		ledger := storyJSON([]byte(raw))
		result := applyState(def, nil, false, ledger, true, []any{storyObject{"op": "set", "path": "", "value": 2, "why": "edit"}}, "user")
		if result.Initialized || result.Valid || result.Applied || result.Changed || !result.RuntimeExists || !stateEqual(result.Runtime, ledger) || !sessionHas(result, "session_read_only") || len(result.Effects) != 0 {
			t.Fatal(raw, result)
		}
	}
}

func TestStateSessionArrayChangesAndAudit(t *testing.T) {
	def := storyFixture(t, `{"schema":{"properties":{"a/b":{"type":"array","items":{"type":"integer"}},"missing":{"type":"null"}}}}`)
	before := storyObject{"a/b": []any{1, 2, 3}}
	ops := []any{
		storyObject{"op": "move", "path": "/a~1b/1", "value": "/a~1b/0", "why": "swap"},
		storyObject{"op": "set", "path": "/missing", "value": nil, "why": "clear"},
		storyObject{"op": "set", "path": "/a~1b/0", "value": math.Inf(1), "why": "bad"},
	}
	result := applyState(def, before, true, nil, false, ops, "user")
	if !result.Applied || !result.Valid || !sessionHas(result, "operation_shape") || len(result.Changes) != 2 {
		t.Fatal(result)
	}
	want := storyFixture(t, `{"path":"/a~1b","actor":"user","why":"swap","oldExists":true,"old":[1,2,3],"newExists":true,"new":[2,1,3]}`)
	if !stateEqual(result.Changes[0], want) || result.Changes[1].(storyObject)["oldExists"] != false || result.Changes[1].(storyObject)["newExists"] != true {
		t.Fatal(result.Changes)
	}
	if _, err := json.Marshal(result.Receipts); err != nil {
		t.Fatal(err)
	}
}

func TestStateSessionNoToolDerivation(t *testing.T) {
	def := storyFixture(t, `{"schema":{"properties":{"n":{"type":"integer"},"d":{"type":"number","x-dsh-derive":{"/":[1,{"var":"n"}]}}}},"rules":[{"when":true,"do":[{"type":"notice","text":"done"}]}]}`)
	old := storyObject{"n": 0, "d": 42}
	fail := applyState(def, old, true, nil, false, nil, "model")
	if fail.Valid || fail.Applied || fail.Changed || len(fail.Effects) != 0 || !stateEqual(old, fail.Value) || len(fail.Receipts) != 1 || fail.Receipts[0].(storyObject)["accepted"] != false {
		t.Fatal(fail)
	}
	old["n"] = 2
	ok := applyState(def, old, true, nil, false, nil, "model")
	if !ok.Valid || !ok.Applied || !ok.Changed || !stateEqual(ok.Value, storyObject{"n": 2, "d": 0.5}) || len(ok.Effects) != 1 || ok.Changes[0].(storyObject)["why"] != "derive" {
		t.Fatal(ok)
	}
}
