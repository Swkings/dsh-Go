package tavern

import (
	"bytes"
	"errors"
	"testing"
)

func eventRulesAddon(t *testing.T, l *Library) PackVersion {
	t.Helper()
	m := nativeEventManifest(t, "1")
	removeEventRoot(m)
	own := m["dshgo"].(storyObject)
	registry := own["director"].(storyObject)["eventRules"].(storyObject)
	mixed := packRows(registry["rules"])[0]
	mixed["do"] = append(mixed["do"].([]any), storyObject{"type": "prompt", "text": "next {{user}}"})
	return turnStoryPack(t, l, "outpost", "1", string(encoded(own)))
}

func proposeBothBells(items []eventTarget) []DirectorEvent {
	return []DirectorEvent{{Name: items[1].WireName, Data: "first"}, {Name: items[0].WireName, Data: "second"}}
}

func TestPackStateEventHostAdoption(t *testing.T) {
	host := storyFixture(t, ordinaryEventHost)["extensions"].(storyObject)["dshgo"].(storyObject)
	card := fields{"stateDefinition": encoded(host["state"])}
	m := nativeEventManifest(t, "1")
	removeEventRoot(m)
	packs := stateConfigPacks("a", "b")
	sources := []packDefinitionSource{{"a", m}, {"b", m}}
	cfg := composePackStateConfig(card, packs, sources, false)
	saved := fields{"messageVariables": encoded(storyObject{"dshgo": storyObject{"cargo": 2, "locked": 7}})}
	prompt := storyObject{"id": "prior", "text": "notice"}
	for _, origin := range []string{"legacy", "pack"} {
		source := cfg.active["a"].identity()
		source["kind"] = origin
		prompt["executionSource"] = source
		saved["dshgoStateRuntime"] = encoded(storyObject{"version": 1, "pendingPrompts": []any{prompt}})
		if cfg.permits(nil, saved, false) != (origin == "legacy") {
			t.Fatal("unverified ordinary prompt source", origin)
		}
	}
	delete(saved, "dshgoStateRuntime")
	saved[packRuntimeKey] = encoded(storyObject{"v": 1, "bindings": storyObject{}})
	if cfg.permits(nil, saved, false) {
		t.Fatal("unverified pack runtime adopted")
	}
	delete(saved, packRuntimeKey)
	saved["messageVariables"] = encoded(storyObject{"dshgo": storyObject{"cargo": 2, "locked": 7, "undeclared": 1}})
	if cfg.permits(nil, saved, false) {
		t.Fatal("unshared value exposed")
	}
	for _, key := range []string{"init", "summary", "schema"} {
		other := storyCopy(m).(storyObject)
		other["dshgo"].(storyObject)["state"].(storyObject)[key] = storyObject{}
		sources[1].manifest = other
		if next := composePackStateConfig(card, packs, sources, false); next.id != "" {
			t.Fatal("addon replaced", key)
		}
	}
	sources[1].manifest = m
	state := host["state"].(storyObject)
	state["schema"].(storyObject)["properties"].(storyObject)["cargo"].(storyObject)["x-dsh-hidden"] = true
	card["stateDefinition"] = encoded(state)
	if next := composePackStateConfig(card, packs, sources, false); next.id != "" {
		t.Fatal("hidden host admitted")
	}
}

func TestPackStateEventHostSources(t *testing.T) {
	l, card, id := directorLibrary(t, ordinaryEventHost, "")
	assertEventState(t, l, card, id, 1)
	scope := PackTarget{Kind: "chat", CardID: card, ChatID: id}
	version := eventRulesAddon(t, l)
	first := addBound(t, l, PackTarget{Kind: "character", CardID: card}, version)
	second := addBound(t, l, scope, version)
	view, err := l.Bindings(scope)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := l.PreviewBindings(scope, view.Token, nil)
	if err != nil || preview.Composition == nil || preview.Composition.Events == nil || preview.Composition.Events.Handlers != 4 ||
		preview.Composition.State == nil || preview.Composition.State.Rules != 3 ||
		bytes.Contains(encoded([]any{preview.Composition.State, preview.Composition.Events}), []byte("private-")) {
		t.Fatal("host rules or event declarations omitted or exposed", err, preview.Composition)
	}
	d, err := l.SetDirector(card, id, true, 100)
	if err != nil || !d.PackStateEventsAvailable || d.PackStateEventsEnabled || d.PackPromptsAvailable {
		t.Fatal("existing host not recognized or authority implicit", err, d.Events)
	}
	// The card's rule and the two bound rules can run under ordinary
	// automation before authority is granted to any director proposal.
	eventStep(t, l, card, id, "stop", false)
	assertEventState(t, l, card, id, 4)
	grant := grantOrdinaryEvents(t, l, card, id)
	if grant.Events["handlers"] != 2 {
		t.Fatal("implicit prompt authority", grant.Events)
	}
	planPackEvent(t, l, card, id, 2, proposeBell)
	stateOnly := eventStep(t, l, card, id, "stop", false)
	if stateOnly.Events["consumed"] != 1 || stateOnly.Events["pending"] != 0 {
		t.Fatal("unqualified proposal or prompt executed", stateOnly.Events)
	}
	assertEventState(t, l, card, id, 5)
	allowPackPrompts(t, l, card, id)
	planPackEvent(t, l, card, id, 2, proposeBothBells)
	both := eventStep(t, l, card, id, "stop", false)
	if both.Events["consumed"] != 5 || both.Events["fired"] != 2 || both.Events["pending"] != 2 {
		t.Fatal("shared handler ids collapsed", both.Events)
	}
	atBoth := assertEventState(t, l, card, id, 13)
	saved, _ := storyBranch(t, l, card, id)
	rows := storyJSON(saved[packRuntimeKey]).(storyObject)["bindings"].(storyObject)
	for _, key := range []string{first, second} {
		row := rows[key].(storyObject)
		if !stateEqual(row["rules"], []any{"private-mixed"}) || !stateEqual(row["events"].(storyObject)["once"], []any{"private-mixed"}) {
			t.Fatal("crossed consumption domains")
		}
	}
	planPackEvent(t, l, card, id, 2, proposeBothBells)
	editBound(t, l, scope, PackEdit{Kind: "setEnabled", BindingID: second, Enabled: new(false)})
	if _, err := l.SetDirectorPackStateEvents(card, id, true, grant.PackStateEventsRegistry); !errors.Is(err, errPackStateStale) {
		t.Fatal("authorization outlived the second binding", err)
	}
	d, err = l.Director(card, id)
	if err != nil || !d.Stale || d.PackStateEventsEnabled || d.Events["pending"] != 0 || d.Events["consumed"] != 5 {
		t.Fatal("reused the old plan or rewrote event history", err, d.Events)
	}
	grantOrdinaryEvents(t, l, card, id)
	allowPackPrompts(t, l, card, id)
	eventStep(t, l, card, id, "stop", false)
	assertEventState(t, l, card, id, 13)
	planPackEvent(t, l, card, id, 1, proposeBell)
	one := eventStep(t, l, card, id, "stop", false)
	if one.Events["consumed"] != 4 || one.Events["fired"] != 1 {
		t.Fatal("active source inherited sibling consumption", one.Events)
	}
	assertEventState(t, l, card, id, 14)
	if _, err := l.Change(card, id, atBoth.NodeID+1, "branch", "retry"); err != nil {
		t.Fatal(err)
	}
	assertEventState(t, l, card, id, 13)
	editBound(t, l, PackTarget{Kind: "character", CardID: card}, PackEdit{Kind: "remove", BindingID: first})
	v := assertEventState(t, l, card, id, 13)
	if edit, err := l.SetStateValue(card, id, v.Revision, "/cargo", "20"); err != nil || !edit.Applied {
		t.Fatal("card owner lost state after withdrawal", err)
	}
	eventStep(t, l, card, id, "stop", false)
	assertEventState(t, l, card, id, 20)
}

func TestPackStateEventPackSources(t *testing.T) {
	l, card, _ := directorLibrary(t, directorCardJSON, "")
	global := PackTarget{Kind: "global"}
	root := installNativeEvents(t, l, "1")
	primary := addBound(t, l, global, root)
	chat, err := l.New(card, "Guest", "")
	if err != nil {
		t.Fatal(err)
	}
	id := chat.ID
	if _, err := l.SetDirector(card, id, true, 100); err != nil {
		t.Fatal(err)
	}
	grantOrdinaryEvents(t, l, card, id)
	allowPackPrompts(t, l, card, id)
	planPackEvent(t, l, card, id, 1, proposeBell)
	eventStep(t, l, card, id, "stop", false)
	assertEventState(t, l, card, id, 6)
	scope := PackTarget{Kind: "chat", CardID: card, ChatID: id}
	addBound(t, l, scope, eventRulesAddon(t, l))
	grantOrdinaryEvents(t, l, card, id)
	allowPackPrompts(t, l, card, id)
	planPackEvent(t, l, card, id, 2, proposeBothBells)
	result := eventStep(t, l, card, id, "stop", false)
	if result.Events["consumed"] != 5 || result.Events["fired"] != 2 || result.Events["pending"] != 1 {
		t.Fatal("rule addon consumed a sibling handler or revived its prompt", result.Events)
	}
	assertEventState(t, l, card, id, 12)
	editBound(t, l, global, PackEdit{Kind: "remove", BindingID: primary})
	check := func() {
		t.Helper()
		d, err := l.Director(card, id)
		if err != nil || d.PackStateEventsAvailable || d.PackPromptsAvailable || d.Events["pending"] != 0 || d.Events["executable"] == true || stateRead(t, l, card, id).Writable {
			t.Fatal("unverified root became authoritative", err)
		}
	}
	check()
	// The same installed version with a different binding is a new owner.
	addBound(t, l, global, root)
	check()
}
