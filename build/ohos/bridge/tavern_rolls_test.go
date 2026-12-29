//go:build server && ohos

package main

import "testing"

func TestTavernRollsReadback(t *testing.T) {
	v := openTavern(t)
	v.start("TavernImportCard")
	v.stage("card", "guide.json", []byte(`{"name":"Guide","first_mes":"Hello"}`))
	card := v.result("").(map[string]any)["id"]
	v.start("TavernNewChat", card, "Sailor")
	id := v.result("").(map[string]any)["id"]
	revision := func(enabled bool) string {
		v.start("TavernRolls", card, id)
		panel := v.result("").(map[string]any)
		rev := panel["revision"].(string)
		if rev == "" || panel["enabled"] != enabled || panel["protected"] != false || len(panel["receipts"].([]any)) != 0 {
			t.Fatal("unexpected roll authorization")
		}
		return rev
	}
	start := revision(false)
	v.start("TavernSetRolls", card, id, true, start)
	v.result("")
	active := revision(true)
	v.start("TavernSetRolls", card, id, false, start)
	v.result("tavern/roll-stale")
	v.start("TavernSetRolls", card, id, false, active)
	v.result("")
	if revision(false) == start {
		t.Fatal("old consent can be replayed")
	}
}
