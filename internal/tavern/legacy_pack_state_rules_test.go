package tavern

import (
	"fmt"
	"maps"
	"testing"
)

func TestLegacyPackStateRuleHistory(t *testing.T) {
	const rule = `{"id":"same","once":true,"when":true,"do":[{"type":"state","ops":[{"op":"add","path":"","value":1,"why":"count"}]}]}`
	card := fields{"stateDefinition": []byte(`{"schema":{"type":"integer"},"rules":[` + rule + `]}`)}
	packs := directorPacks{{Bindings: []PackBinding{
		{BindingID: "first", PackRef: PackRef{"install", "one"}, OnceEpoch: 2, Enabled: true},
		{BindingID: "second", PackRef: PackRef{"install", "two"}, OnceEpoch: 3, Enabled: true},
	}}}
	sources := []packDefinitionSource{packRuleFixture(t, "first", rule), packRuleFixture(t, "second", rule)}
	doc, err := parseTree([]byte("{}\n" + `{"mes":"hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	current := func() *packStateConfig { return doc.currentPackState(card, packs, sources) }
	s := current().snapshot
	s.bindLegacyVersions([]string{"one", "two"})
	s.LegacyCheck = s.configID()
	id := fmt.Sprintf("%x", s.Sources)
	doc[0].PackStates = map[string]packStateSnapshot{id: s}
	saved := fields{packConfigKey: encoded(id),
		"messageVariables":  []byte(`{"dshgo":2}`),
		"dshgoStateRuntime": []byte(`{"version":1,"firedRules":["id:same"]}`),
		packRuntimeKey:      []byte(`{"v":1,"bindings":{"first":{"installedPackId":"install","onceEpoch":2,"rules":["same"]}}}`)}
	restore := func(state fields) (*packStateConfig, bool) {
		t.Helper()
		if err := doc[doc.leaf()].putMacroState(state); err != nil {
			t.Fatal(err)
		}
		return doc.savedPackState(doc.leaf())
	}
	previous, ok := restore(saved)
	if !ok || previous == nil || !current().permits(previous, saved, false) {
		t.Fatal("matching historical source rejected")
	}
	result := startPackStateSession(previous.composition, previous.active, saved).finish(true)
	if !result.Applied || !stateEqual(result.Value, 3) || result.PackRuntime == nil {
		t.Fatal("unfired sibling was not independently eligible")
	}
	second := &packs[0].Bindings[1]
	second.PackRef.PackVersion = "three"
	if current().permits(previous, saved, false) {
		t.Fatal("same definition at different version adopted")
	}
	second.PackRef.PackVersion = "two"
	second.OnceEpoch++
	if current().permits(previous, saved, false) {
		t.Fatal("new epoch adopted")
	}
	second.OnceEpoch--
	sources[0], sources[1] = sources[1], sources[0]
	if current().permits(previous, saved, false) {
		t.Fatal("changed source order adopted")
	}

	for _, tc := range []struct{ name, key, raw string }{
		{"prompt", "dshgoStateRuntime", `{"version":1,"firedRules":["id:same"],"pendingPrompts":[{"text":"private"}]}`},
		{"host-id", "dshgoStateRuntime", `{"version":1,"firedRules":["same"]}`},
		{"duplicate", "dshgoStateRuntime", `{"version":1,"firedRules":["id:same","id:same"]}`},
		{"binding", packRuntimeKey, `{"v":1,"bindings":{"other":{"installedPackId":"install","onceEpoch":2,"rules":["same"]}}}`},
		{"installation", packRuntimeKey, `{"v":1,"bindings":{"first":{"installedPackId":"detached","onceEpoch":2,"rules":["same"]}}}`},
		{"epoch", packRuntimeKey, `{"v":1,"bindings":{"first":{"installedPackId":"install","onceEpoch":3,"rules":["same"]}}}`},
		{"rule-id", packRuntimeKey, `{"v":1,"bindings":{"first":{"installedPackId":"install","onceEpoch":2,"rules":["id:same"]}}}`},
		{"unknown", packRuntimeKey, `{"v":1,"bindings":{"first":{"installedPackId":"install","onceEpoch":2,"rules":["same"],"future":{}}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := maps.Clone(saved)
			row[tc.key] = []byte(tc.raw)
			if _, ok := restore(row); ok {
				t.Fatal("unverified ledger admitted")
			}
		})
	}
}
