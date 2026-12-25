package tavern

import (
	"fmt"
	"strings"
	"testing"
)

func TestStateRulesOrderAndOnce(t *testing.T) {
	def := storyFixture(t, `{"schema":{"type":"integer","default":0},"rules":[
  {"id":"earlier","when":{"==":[{"var":""},1]},"do":[{"type":"state","ops":[{"op":"set","path":"","value":42,"why":"missed"}]}]},
  {"id":"done","when":true,"once":true,"do":[]},
  {"id":"error","when":{"/":[1,0]},"do":[]},
  {"id":"denied","when":true,"once":true,"do":[{"type":"state","ops":[{"op":"set","path":"","value":"bad","why":"invalid"}]}]},
  {"id":"noop","when":true,"once":true,"do":[{"type":"state","ops":[{"op":"set","path":"","value":0,"why":"same"}]}]},
  {"id":"first","when":true,"do":[{"type":"state","ops":[{"op":"add","path":"","value":1,"why":"add"}]}]},
  {"id":"last","when":{"==":[{"var":""},1]},"do":[{"type":"notice","text":"last"}]}
 ]}`)
	runtime := storyObject{"version": 1, "firedRules": []any{"id:done"}}
	result := applyState(def, nil, false, runtime, true, nil, "model")
	if !result.Applied || !stateEqual(result.Value, 1) || len(result.Effects) != 1 ||
		!stateEqual(result.Runtime.(storyObject)["firedRules"], []any{"id:done", "id:noop"}) {
		t.Fatal(result)
	}
	for i, status := range []string{"not_matched", "once_skipped", "condition_error", "matched", "", "matched", "", "matched", "", "matched"} {
		row := result.Receipts[i].(storyObject)
		if row["index"] != i || status != "" && (row["status"] != status || row["consumedOnce"] != (i == 5)) {
			t.Fatal(row)
		}
	}
	if result.Receipts[2].(storyObject)["issues"].([]any)[0].(storyObject)["path"] != "/rules/2/when" ||
		result.Receipts[3].(storyObject)["actionAccepted"] != false || result.Receipts[6].(storyObject)["changed"] != false {
		t.Fatal(result.Receipts)
	}
}

func TestStateRulesIdentityAndValidation(t *testing.T) {
	def := storyFixture(t, `{"schema":{"type":"integer","default":0},"rules":[
   {"when":true,"once":true,"do":[{"type":"notice","text":"一次"}]},
   {"do":[{"text":"一次","type":"notice"}],"once":true,"when":true},
   {"id":"dup","when":true,"do":[]},
   {"id":"dup","when":false,"do":[]},
   {"id":"disabled","when":true,"do":[{"type":"notice","text":"do not run"},{"type":"notice","text":"bad","extra":1}]},
   {"id":"invalid","when":{"if":[true,true,{"outside":[] }]},"do":[]},
   {"id":"meta","when":true,"extra":2,"do":[]}
 ]}`)
	result := applyState(def, nil, false, nil, false, nil, "model")
	const hash = "auto:7b6641e4e1b984c04ecb9efab8defcad6326bf8178862f56413fd5285b4c7ae2:"
	if !result.Applied || len(result.Receipts) != 3 || len(result.Effects) != 2 || !stateEqual(result.Runtime.(storyObject)["firedRules"], []any{hash + "0", hash + "1"}) {
		t.Fatal(result)
	}
	for _, code := range []string{"rule_duplicate_id", "rule_action", "logic_operator", "rule_unknown"} {
		if !sessionHas(result, code) {
			t.Fatal(code, result.Issues)
		}
	}
	again := applyState(def, result.Value, true, result.Runtime, true, nil, "model")
	if len(again.Effects) != 0 || again.Changed {
		t.Fatal(again)
	}
}

func TestStateRulesBudgets(t *testing.T) {
	op := storyObject{"op": "set", "path": "", "value": 0, "why": "same"}
	action := storyObject{"type": "state", "ops": []any{op, op}}
	notice := storyObject{"type": "notice", "text": "ok"}
	def := storyFixture(t, `{"schema":{"type":"integer","default":0}}`)
	ops := make([]any, 256)
	actions := make([]any, 257)
	rules := make([]any, 257)
	for i := range rules {
		if i < len(ops) {
			ops[i] = op
		}
		actions[i] = notice
		rules[i] = storyObject{"id": fmt.Sprint(i), "when": true, "do": []any{notice}}
	}
	rule := storyObject{"id": "limited", "once": true, "when": true, "do": []any{action}}
	def["rules"] = []any{rule}
	full := applyState(def, nil, false, nil, false, ops, "user")
	if !full.Applied || full.RuntimeExists || !sessionHas(full, "operations_limit") || len(full.Receipts) != 258 ||
		full.Receipts[257].(storyObject)["skippedCount"] != 2 {
		t.Fatal(full.Issues)
	}
	rule["do"] = actions
	limited := applyState(def, nil, false, nil, false, nil, "model")
	if !limited.Valid || len(limited.Effects) != 256 || !sessionHas(limited, "rule_actions_limit") || limited.Receipts[0].(storyObject)["consumedOnce"] != true {
		t.Fatal(limited.Issues)
	}
	rule["do"] = []any{notice, storyObject{"type": "prompt", "text": strings.Repeat("界", 90000)}, action}
	size := applyState(def, nil, false, nil, false, nil, "model")
	if !size.Valid || len(size.Effects) != 1 || !sessionHas(size, "rule_effects_limit") || len(size.Receipts) != 1 || size.Receipts[0].(storyObject)["consumedOnce"] != true {
		t.Fatal(size.Issues)
	}
	def["rules"] = rules
	count := applyState(def, nil, false, nil, false, nil, "model")
	if !count.Valid || len(count.Effects) != 256 || !sessionHas(count, "rules_limit") {
		t.Fatal(count.Issues)
	}
}
