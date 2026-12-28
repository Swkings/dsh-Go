//go:build server && ohos

package main

import "testing"

func TestTavernStateReadback(t *testing.T) {
	v := openTavern(t)
	v.start("TavernImportCard")
	v.stage("card", "day.json", []byte(`{"name":"Ship","first_mes":"Hello","extensions":{"dshgo":{"state":{"schema":{"type":"integer","default":2,"maximum":9}}}}}`))
	card := v.result("").(map[string]any)["id"].(string)
	v.start("TavernNewChat", card, "Sailor")
	id := v.result("").(map[string]any)["id"].(string)
	v.start("TavernState", card, id)
	before := v.result("").(map[string]any)
	if before["values"] != float64(2) || before["automaticEnabled"] != true {
		t.Fatal("initial state missing")
	}
	v.start("TavernSetStateEnabled", card, id, before["revision"], false)
	off := v.result("").(map[string]any)
	v.start("TavernSetStateValue", card, id, before["revision"], "", "3")
	v.result("tavern/state-stale")
	v.start("TavernSetStateValue", card, id, off["revision"], "", "42")
	result := v.result("").(map[string]any)
	if result["applied"] != true || result["changed"] != true {
		t.Fatal("manual edit not applied")
	}
	v.start("TavernState", card, id)
	after := v.result("").(map[string]any)
	if after["values"] != float64(9) || after["automaticEnabled"] != false {
		t.Fatal("state limit or toggle not saved")
	}
	v.start("TavernAgentRuns", card, id)
	runs := v.result("").([]any)
	if len(runs) != 1 {
		t.Fatal("stale edit created history")
	}
	run := runs[0].(map[string]any)
	if run["kind"] != "state.user" || run["committed"] != true || run["current"] != true ||
		run["node"] != after["nodeId"] || run["changes"] != float64(1) || run["accepted"] != float64(1) {
		t.Fatal("missing committed change")
	}
}
