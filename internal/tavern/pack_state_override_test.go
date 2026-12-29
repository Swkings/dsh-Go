package tavern

import (
	"bytes"
	"errors"
	"testing"
)

func TestPackStateEventOverridePrivacy(t *testing.T) {
	root := nativeEventManifest(t, "1")
	winner := storyFixture(t, `{"schemaPatches":[{"path":"/locked","node":{"type":"integer","default":7}}]}`)
	packs := stateConfigPacks("root", "middle", "winner")
	compose := func(host fields, first, second storyObject) *packStateConfig {
		return composePackStateConfig(host, packs, []packDefinitionSource{{"root", first}, {"middle", second}, {"winner", winner}}, false)
	}
	for _, bad := range []string{
		`{"type":"integer","x-dsh-hidden":true}`,
		`{"properties":{"slot":{"x-dsh-hidden":true}}}`,
		`{"type":"string","pattern":"private"}`,
	} {
		unsafe := storyFixture(t, bad)
		middle := storyObject{"schemaPatches": []any{storyObject{"path": "/locked", "node": unsafe}}}
		if compose(nil, root, middle).id != "" {
			t.Fatal("hidden or unsupported intermediate node accepted")
		}
		private := storyCopy(root).(storyObject)
		state := private["dshgo"].(storyObject)["state"].(storyObject)
		state["schema"].(storyObject)["properties"].(storyObject)["locked"] = unsafe
		packRows(private["schemaPatches"])[0]["node"] = state["schema"]
		if compose(nil, private, nil).id != "" {
			t.Fatal("private root field exposed by override")
		}
		host := fields{"stateDefinition": encoded(state)}
		removeEventRoot(private)
		if compose(host, private, nil).id != "" {
			t.Fatal("private card field exposed by override")
		}
	}
}

func TestPackStateEventOverrideParent(t *testing.T) {
	root := nativeEventManifest(t, "1")
	schema := root["dshgo"].(storyObject)["state"].(storyObject)["schema"].(storyObject)
	schema["properties"].(storyObject)["bag"] = storyObject{"type": "object"}
	high := storyFixture(t, `{"schemaPatches":[{"path":"/bag","node":{"type":"object","properties":{"item":{"type":"string"}}}}]}`)
	packs := stateConfigPacks("root", "low", "high")
	compose := func(path string) *packStateConfig {
		low := storyObject{"schemaPatches": []any{storyObject{"path": path, "node": storyObject{"type": "integer"}}}}
		return composePackStateConfig(nil, packs, []packDefinitionSource{{"root", root}, {"low", low}, {"high", high}}, false)
	}
	first, second := compose("/bag/old~1key"), compose("/bag/different")
	saved := fields{"messageVariables": encoded(storyObject{"dshgo": storyObject{"cargo": 1, "locked": 7}})}
	if first.events == nil || second.events == nil || !first.permits(first, saved, false) ||
		second.permits(first, saved, false) || !stateEqual(first.definition(), second.definition()) {
		t.Fatal("an overridden child lost its source path")
	}

	field := first.composition.owner("/state/schema/properties/bag")
	refs := map[string]storyObject{"root": {"bindingId": "root"}, "low": {"bindingId": "low"}, "high": {"bindingId": "high"}}
	fact := storyObject{"path": field.path, "sourcePath": "/schemaPatches/0/node", "winner": refs["high"], "shadowed": []any{refs["root"], refs["low"]}}
	if !field.matchesLegacyOwner(fact, refs) {
		t.Fatal("expected the parent and prior child in declaration order")
	}
	for _, bad := range []any{nil, []any{}, []any{refs["root"]}, []any{refs["low"], refs["root"]}, []any{refs["root"], refs["high"]}} {
		fact["shadowed"] = bad
		if field.matchesLegacyOwner(fact, refs) {
			t.Fatal("incorrect historical owner sequence")
		}
	}
}

func TestPackStateEventOverrideBranch(t *testing.T) {
	l, card, _ := directorLibrary(t, ordinaryEventHost, "")
	scope := PackTarget{Kind: "character", CardID: card}
	bind := func(id string, value int, events bool) string {
		patch := storyObject{"path": "/locked", "node": storyObject{"type": "integer", "default": value, "x-dsh-by": []any{"user"}}}
		manifest := storyObject{"formatVersion": 1, "packId": id, "packVersion": "1", "schemaPatches": []any{patch}}
		if events {
			manifest["dshgo"] = storyFixture(t, ordinaryEventRules)
		}
		raw, err := encodePack(manifest, nil)
		if err != nil {
			t.Fatal(err)
		}
		got, err := l.ImportPack(t.Context(), raw)
		if err != nil {
			t.Fatal(err)
		}
		return addBound(t, l, scope, got.Version)
	}
	a, b, c := bind("low", 4, false), bind("middle", 5, false), bind("winner", 7, true)
	chat, err := l.New(card, "Guest", "")
	if err != nil {
		t.Fatal(err)
	}
	id := chat.ID
	d, err := l.SetDirector(card, id, true, 100)
	if err != nil || d.PackStateEventsEnabled || !d.PackStateEventsAvailable || d.Events["handlers"] != 0 {
		t.Fatal("missing explicit permission", err)
	}
	eventStep(t, l, card, id, "stop", false)
	assertEventState(t, l, card, id, 2)
	grant := grantOrdinaryEvents(t, l, card, id)
	planPackEvent(t, l, card, id, 1, proposeBell)
	eventStep(t, l, card, id, "stop", false)
	s := assertEventState(t, l, card, id, 6)
	edit, err := l.SetStateValue(card, id, s.Revision, "/cargo", "8")
	if err != nil || !edit.Applied {
		t.Fatal("public field edit", err)
	}
	at := assertEventState(t, l, card, id, 8)
	planPackEvent(t, l, card, id, 1, proposeBell)
	eventStep(t, l, card, id, "stop", false)
	assertEventState(t, l, card, id, 9)
	if _, err = l.Change(card, id, at.NodeID+1, "branch", "retry"); err != nil {
		t.Fatal(err)
	}
	assertEventState(t, l, card, id, 8)
	planPackEvent(t, l, card, id, 1, proposeBell)

	// The winner and the effective schema are unchanged, but the predecessor
	// order is part of the saved definition.
	reorder := func(ids ...string) { editBound(t, l, scope, PackEdit{Kind: "reorder", BindingIDs: ids}) }
	checkUnavailable := func() {
		t.Helper()
		fresh := &Library{dir: l.dir}
		defer fresh.Close()
		old := stateRead(t, fresh, card, id)
		if old.Writable || !stateEqual(old.Values, at.Values) {
			t.Fatal("old branch overwritten or lost")
		}
		if _, err := fresh.SetStateValue(card, id, old.Revision, "/cargo", "12"); !errors.Is(err, errStateProtected) {
			t.Fatal("unverified edit", err)
		}
		v, err := fresh.Director(card, id)
		if err != nil || !v.Stale || v.PackStateEventsAvailable || v.Events["executable"] == true || bytes.Contains(encoded(v), []byte("private-")) {
			t.Fatal("different source order inherited authority or exposed a handler", err)
		}
		if _, err := fresh.SetDirectorPackStateEvents(card, id, true, grant.PackStateEventsRegistry); !errors.Is(err, errPackStateUnavailable) {
			t.Fatal("old grant accepted", err)
		}
	}
	reorder(b, a, c)
	checkUnavailable()
	reorder(a, b, c)
	assertEventState(t, l, card, id, 8)
	if v, err := l.Director(card, id); err != nil || !v.PackStateEventsAvailable || v.PackStateEventsEnabled || !v.Stale {
		t.Fatal("old grant revived after reorder", err)
	}
	grantOrdinaryEvents(t, l, card, id)
	eventStep(t, l, card, id, "stop", false)
	assertEventState(t, l, card, id, 8)
	planPackEvent(t, l, card, id, 1, proposeBell)
	editBound(t, l, scope, PackEdit{Kind: "remove", BindingID: b})
	checkUnavailable()
}
