package tavern

import (
	"bytes"
	"errors"
	"testing"
)

func splitEventField(m storyObject) storyObject {
	schema := m["dshgo"].(storyObject)["state"].(storyObject)["schema"].(storyObject)
	props := schema["properties"].(storyObject)
	locked := props["locked"]
	delete(props, "locked")
	return storyObject{"path": "/locked", "node": locked}
}

func TestPackStateEventFieldOwners(t *testing.T) {
	root := nativeEventManifest(t, "1")
	patch := splitEventField(root)
	addon := storyObject{"schemaPatches": []any{patch}}
	packs := stateConfigPacks("root", "first", "second")
	compose := func(first, second storyObject) *packStateConfig {
		return composePackStateConfig(nil, packs, []packDefinitionSource{{"root", root}, {"first", first}, {"second", second}}, false)
	}
	cfg := compose(addon, nil)
	if cfg.id == "" || cfg.events == nil || len(cfg.events.handlers) != 2 {
		t.Fatal("distinct public schema fields refused")
	}
	saved := fields{"messageVariables": encoded(storyObject{"dshgo": storyObject{"cargo": 2, "locked": 7}})}
	if !cfg.permits(cfg, saved, false) {
		t.Fatal("cannot read original composition")
	}
	moved := compose(nil, addon)
	if moved.events == nil || moved.permits(cfg, saved, false) || !stateEqual(moved.definition(), cfg.definition()) {
		t.Fatal("another binding acquired an identical field")
	}
	packs[0].Bindings[1].PackRef.InstalledPackID = "other"
	if compose(addon, nil).permits(cfg, saved, false) {
		t.Fatal("another installation acquired the same field binding")
	}
	packs[0].Bindings[1].PackRef.InstalledPackID = "installed"
	if repeated := compose(addon, addon); repeated.events == nil || !repeated.permits(repeated, saved, false) ||
		repeated.permits(cfg, saved, false) || repeated.permits(moved, saved, false) {
		t.Fatal("field override must retain its own winner and shadowed sources")
	}
	renamed := storyCopy(addon).(storyObject)
	packRows(renamed["schemaPatches"])[0]["path"] = "/new"
	// Even if an optional field is absent, its declaration must not be replaced.
	saved["messageVariables"] = encoded(storyObject{"dshgo": storyObject{"cargo": 2}})
	if !cfg.permits(cfg, saved, false) || compose(renamed, nil).permits(cfg, saved, false) || compose(nil, nil).permits(cfg, saved, false) {
		t.Fatal("ownership changed for an absent field")
	}
	child := storyCopy(addon).(storyObject)
	packRows(child["schemaPatches"])[0]["path"] = "/cargo"
	if compose(child, nil).events == nil {
		t.Fatal("public child of the root cannot be overridden")
	}
	for _, bad := range []string{"hidden", "init", "root"} {
		candidate := storyCopy(addon).(storyObject)
		slot := packRows(candidate["schemaPatches"])[0]
		switch bad {
		case "hidden":
			slot["node"].(storyObject)["x-dsh-hidden"] = true
		case "init":
			candidate["dshgo"] = storyObject{"state": storyObject{"init": storyObject{"cargo": 4}}}
		case "root":
			slot["path"] = ""
		}
		if compose(candidate, nil).id != "" {
			t.Fatal("unsafe schema amendment", bad)
		}
	}
}

func TestPackStateEventFieldTurn(t *testing.T) {
	cardData := storyFixture(t, ordinaryEventHost)
	addon := storyObject{"formatVersion": 1, "packId": "harbor", "packVersion": "one", "dshgo": storyFixture(t, ordinaryEventRules)}
	addon["schemaPatches"] = []any{splitEventField(cardData["extensions"].(storyObject))}
	l, card, prior := directorLibrary(t, string(encoded(cardData)), "")
	raw, err := encodePack(addon, nil)
	if err != nil {
		t.Fatal(err)
	}
	installed, err := l.ImportPack(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	scope := PackTarget{Kind: "character", CardID: card}
	binding := addBound(t, l, scope, installed.Version)
	if d, err := l.Director(card, prior); err != nil || d.PackStateEventsAvailable || stateRead(t, l, card, prior).Writable {
		t.Fatal("old value adopted new field ownership", err)
	}
	chat, err := l.New(card, "Guest", "")
	if err != nil {
		t.Fatal(err)
	}
	id := chat.ID
	assertEventState(t, l, card, id, 1)
	before, err := l.SetDirector(card, id, true, 100)
	if err != nil || !before.PackStateEventsAvailable || before.PackStateEventsEnabled || before.Events["handlers"] != 0 {
		t.Fatal("event authority before consent", err)
	}
	eventStep(t, l, card, id, "stop", false)
	assertEventState(t, l, card, id, 2)
	grant := grantOrdinaryEvents(t, l, card, id)
	planPackEvent(t, l, card, id, 1, proposeBell)
	after := eventStep(t, l, card, id, "stop", false)
	if after.Events["consumed"] != 2 || after.Events["fired"] != 1 {
		t.Fatal("event effects", after.Events)
	}
	saved := assertEventState(t, l, card, id, 6)
	view, err := l.Bindings(scope)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := l.PreviewBindings(scope, view.Token, nil)
	if err != nil || preview.Composition == nil || preview.Composition.Events == nil || preview.Composition.Events.Handlers != 2 || bytes.Contains(encoded(preview.Composition), []byte("private-")) {
		t.Fatal("unavailable or private preview", err)
	}
	editBound(t, l, scope, PackEdit{Kind: "remove", BindingID: binding})
	addBound(t, l, scope, installed.Version)
	reopened := &Library{dir: l.dir}
	t.Cleanup(reopened.Close)
	panel, err := reopened.Director(card, id)
	// The old chat-wide grant remains revocable, never executable.
	if err != nil || panel.PackStateEventsAvailable || panel.Events["executable"] != false {
		t.Fatal("replacement acquired permission", err)
	}
	if _, err = reopened.SetDirectorPackStateEvents(card, id, true, grant.PackStateEventsRegistry); !errors.Is(err, errPackStateUnavailable) {
		t.Fatal("replacement accepted old registry", err)
	}
	if revoked, err := reopened.SetDirectorPackStateEvents(card, id, false, ""); err != nil || revoked.PackStateEventsEnabled {
		t.Fatal("superseded authorization could not be revoked", err)
	}
	if v := stateRead(t, reopened, card, id); v.Writable || !stateEqual(v.Values, saved.Values) {
		t.Fatal("rebound field changed existing branch", v.Values)
	}
}
