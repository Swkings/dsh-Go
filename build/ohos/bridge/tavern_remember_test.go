//go:build server && ohos

package main

import "testing"

func TestTavernRememberReadback(t *testing.T) {
	v := openTavern(t)
	v.start("TavernImportCard")
	v.stage("card", "guide.json", []byte(`{"name":"Guide","first_mes":"Hello"}`))
	card := v.result("").(map[string]any)["id"]
	v.start("TavernNewChat", card, "Sailor")
	id := v.result("").(map[string]any)["id"]
	v.start("TavernRemember", card, id)
	before := v.result("").(map[string]any)
	if before["enabled"] != false {
		t.Fatal("collection defaulted on")
	}
	v.start("TavernSetRemember", card, id, true, before["revision"])
	v.result("")
	v.start("TavernRemember", card, id)
	after := v.result("").(map[string]any)
	if after["enabled"] != true || before["revision"] == after["revision"] {
		t.Fatal("grant did not change")
	}
	v.start("TavernDecideRemember", card, id, "unknown", "accept", before["revision"])
	v.result("tavern/remember-stale")
	v.start("TavernDecideRemember", card, id, "unknown", "accept", after["revision"])
	v.result("tavern/remember-unavailable")
}
