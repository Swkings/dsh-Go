package tavern

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

const combinedEventCard = `{"name":"Guide","first_mes":"Welcome","extensions":{"dshgo":{"director":{"eventRules":{"v":1,"rules":[
	{"id":"private-mixed","name":"bell","once":true,"when":true,"do":[
		{"type":"notice","text":"card notice"},{"type":"prompt","text":"next {{user}}"}]},
	{"id":"private-local","name":"bell","when":true,"do":[{"type":"notice","text":"card repeat"}]}
]}}}}}`

func TestPackEventCombinedTurn(t *testing.T) {
	l, card, chat := directorLibrary(t, combinedEventCard, "")
	scope := PackTarget{Kind: "character", CardID: card}
	rules := strings.Replace(promptPackEvents, `"id":"private-mixed"`, `"id":"private-mixed","once":true`, 1)
	rules = strings.Replace(rules, "next {{user}}", "private-pack-prompt", 1)
	id := addBound(t, l, scope, turnStoryPack(t, l, "bells", "1", rules))
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	check := func(s DirectorState, handlers, consumed, pending int, notices ...string) {
		t.Helper()
		panel := s.Events
		if panel["card"] != true || panel["pack"] != true || panel["valid"] != true || panel["executable"] != true ||
			panel["handlers"] != handlers || panel["consumed"] != consumed || panel["pending"] != pending ||
			!slices.Equal(panel["notices"].([]string), notices) || s.Story != nil {
			t.Fatal("combined event status", panel)
		}
		for _, key := range []string{"private-mixed", "private-pack-prompt", "next {{user}}", "executionSource", id, "dshgo.pack.event:"} {
			if bytes.Contains(encoded(panel), []byte(key)) {
				t.Fatal("private event information in panel")
			}
		}
	}
	check(allowPackPrompts(t, l, card, chat), 4, 0, 0)
	names := []string{"bell"}
	plan := planSourceEvents(t, l, card, chat, names, 1, func(items []eventTarget) []DirectorEvent {
		return []DirectorEvent{{Name: items[0].WireName, Data: "bound"}, {Name: "bell", Data: "literal"}}
	})
	check(eventStep(t, l, card, chat, "length", false), 4, 0, 0)
	first := eventStep(t, l, card, chat, "stop", false)
	notices := []string{"private-notice", "local", "card notice", "card repeat"}
	check(first, 4, 4, 2, notices...)
	saved, _ := storyBranch(t, l, card, chat)
	bound, literal := []byte(plan.ID+":event:0"), []byte(plan.ID+":event:1")
	if !bytes.Contains(saved[eventKey], literal) || bytes.Contains(saved[eventKey], bound) ||
		!bytes.Contains(saved[packRuntimeKey], bound) || bytes.Contains(saved[packRuntimeKey], literal) {
		t.Fatal("wrong consumption domain")
	}
	leaf := stateRead(t, l, card, chat).NodeID
	if first.Events["fired"] != 2 {
		t.Fatal("shared once identity")
	}
	reopened := &Library{dir: l.dir}
	t.Cleanup(reopened.Close)
	off, err := reopened.SetDirectorPackPrompts(card, chat, false, "")
	if err != nil || !off.Stale || !slices.Contains(off.Events["issues"].([]string), "director_pack_prompts_disabled") {
		t.Fatal("revoke kept the old plan", err, off.Events)
	}
	check(off, 3, 4, 1, notices...)
	check(eventStep(t, reopened, card, chat, "stop", true), 3, 4, 0)
	editBound(t, reopened, scope, PackEdit{Kind: "remove", BindingID: id})
	planSourceEvents(t, reopened, card, chat, names, 0, func([]eventTarget) []DirectorEvent {
		return []DirectorEvent{{Name: "bell", Data: "literal"}}
	})
	check(eventStep(t, reopened, card, chat, "stop", false), 2, 5, 0, "card repeat")
	now, _ := storyBranch(t, reopened, card, chat)
	if !stateEqual(storyJSON(saved[packRuntimeKey]), storyJSON(now[packRuntimeKey])) {
		t.Fatal("card write changed an inactive pack ledger")
	}
	if _, err := reopened.Change(card, chat, leaf+1, "branch", "another path"); err != nil {
		t.Fatal(err)
	}
	branch, err := reopened.Director(card, chat)
	if err != nil {
		t.Fatal(err)
	}
	check(branch, 2, 4, 1)
}

func TestPackEventCombinedExistingCard(t *testing.T) {
	host := storyFixture(t, ordinaryEventHost)
	host["extensions"].(storyObject)["dshgo"].(storyObject)["director"] = storyFixture(t, ordinaryEventRules)["director"]
	l, card, chat := directorLibrary(t, string(encoded(host)), "")
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	names := []string{"bell"}
	cardOnly := func([]eventTarget) []DirectorEvent { return []DirectorEvent{{Name: "bell", Data: "literal"}} }
	planSourceEvents(t, l, card, chat, names, 0, cardOnly)
	before := eventStep(t, l, card, chat, "stop", false)
	if before.Events["pack"] != nil || before.Events["consumed"] != 2 {
		t.Fatal("missing original ledger")
	}
	// Prior to the first pack write the plain card editor still owns its
	// original action history. Only compare its values with the later view.
	checkCard := func(cargo int) {
		t.Helper()
		s := stateRead(t, l, card, chat)
		if !s.Writable || !stateEqual(s.Values, storyObject{"cargo": cargo, "locked": 7}) {
			t.Fatal("original state changed", s.Values)
		}
	}
	checkCard(6)
	addBound(t, l, PackTarget{Kind: "global"}, turnStoryPack(t, l, "bells", "1", ordinaryEventRules))
	planSourceEvents(t, l, card, chat, names, 0, cardOnly)
	without := eventStep(t, l, card, chat, "stop", false)
	if without.Events["handlers"] != 2 || without.Events["consumed"] != 3 || !slices.Contains(without.Events["issues"].([]string), "director_pack_state_disabled") {
		t.Fatal("grant affected existing card", without.Events)
	}
	checkCard(7)
	grantOrdinaryEvents(t, l, card, chat)
	planSourceEvents(t, l, card, chat, names, 1, func(items []eventTarget) []DirectorEvent {
		return []DirectorEvent{{Name: items[0].WireName, Data: "bound"}}
	})
	both := eventStep(t, l, card, chat, "stop", false)
	if both.Events["handlers"] != 4 || both.Events["consumed"] != 5 || both.Events["fired"] != 2 {
		t.Fatal("pack adopted original consumption", both.Events)
	}
	assertEventState(t, l, card, chat, 11)
	off, err := l.SetDirectorPackStateEvents(card, chat, false, "")
	if err != nil || !off.Stale || off.Events["handlers"] != 2 || off.Events["fired"] != 2 {
		t.Fatal("revoked package lost card authority", err, off.Events)
	}
	planSourceEvents(t, l, card, chat, names, 0, cardOnly)
	if after := eventStep(t, l, card, chat, "stop", false); after.Events["consumed"] != 6 || after.Events["fired"] != 2 {
		t.Fatal("card unable to continue", after.Events)
	}
	assertEventState(t, l, card, chat, 12)
}

func TestPackEventCombinedForeignPrompt(t *testing.T) {
	history := "{}\n" + `{"mes":"A","extra":{"dshgo":{"tavernState":{"dshgoDirectorEventRuntime":{"version":1,"pendingPrompts":[` +
		`{"id":"card","text":"next {{user}}"},{"id":"moved","text":"private-pack-prompt","executionSource":{"kind":"pack"}}]}}}}}`
	l, card, chat := directorLibrary(t, combinedEventCard, history)
	addBound(t, l, PackTarget{Kind: "global"}, turnStoryPack(t, l, "bells", "1", promptPackEvents))
	v, err := l.SetDirector(card, chat, true, 100)
	if err != nil || v.Events["pending"] != 1 {
		t.Fatal("accepted a foreign pending row", err, v.Events)
	}
	if s := eventStep(t, l, card, chat, "stop", true); s.Events["pending"] != 0 {
		t.Fatal("lost delivery", s.Events)
	}
	saved, _ := storyBranch(t, l, card, chat)
	if bytes.Contains(saved[eventKey], []byte("next {{user}}")) || !bytes.Contains(saved[eventKey], []byte("private-pack-prompt")) {
		t.Fatal("discarded an unsupported row or kept a delivered prompt")
	}
}

func TestPackEventCombinedWireReservation(t *testing.T) {
	packs := stateConfigPacks("a")
	sources := []packDefinitionSource{eventPackSource(t, "a")}
	stem := composePackEvents(nil, packs, sources).handlers[0].wireName
	host := storyFixture(t, localPackEvents)
	registry := host["director"].(storyObject)["eventRules"].(storyObject)
	rules := registry["rules"].([]any)
	rules[0].(storyObject)["name"] = stem + ":1"
	registry["rules"] = append(rules, storyObject{"name": stem})
	c := composePackEvents(host, packs, sources)
	if len(c.handlers) != 2 || c.handlers[0].wireName != stem+":2" || c.handlers[1].wireName != stem+":2" {
		t.Fatal("did not reserve original names")
	}
	for i, want := range []int{0, 1, 2} {
		wire := []string{stem, stem + ":1", stem + ":2"}[i]
		got := c.settle(nil, []eventProposal{{"e", "r", wire, ""}}, "run")
		if !got.valid || len(got.effects) != want || (got.hostRuntime != nil) != (i == 1) || got.changed != (i == 2) {
			t.Fatal("crossed wire targets", i)
		}
	}
	registry["rules"] = make([]any, 255)
	if c := composePackEvents(host, packs, sources); len(c.handlers) != 0 || !slices.Contains(c.issues, "event_rules_composition_limit") {
		t.Fatal("broken card slots bypassed the shared declaration limit")
	}
}

func TestPackEventCombinedHistory(t *testing.T) {
	packs := stateConfigPacks("a")
	sources := []packDefinitionSource{eventPackSource(t, "a")}
	host := storyFixture(t, localPackEvents)
	c := composePackEvents(host, packs, sources)
	doc := tree{{Row: fields{}}}
	saved := fields{packRuntimeKey: encoded(c.settle(nil, []eventProposal{{"e", "r", c.handlers[0].wireName, ""}}, "first").runtime)}
	s := c.snapshot(packs, sources)
	s.adopt(doc, saved)
	doc[0].Row["chat_metadata"] = encoded(saved)
	card := fields{"director": encoded(host["director"])}
	if !doc.eventHostState(0, card, saved) || doc.onlyPackEvents(0) {
		t.Fatal("mixed history did not retain its card declaration")
	}
	for _, original := range []string{`{}`, strings.ReplaceAll(localPackEvents, "private-notice", "new text")} {
		other := storyFixture(t, original)
		current := composePackEvents(other, packs, sources)
		current.checkBranch(doc, 0, false)
		card["director"] = encoded(other["director"])
		if len(current.handlers) != 0 || doc.eventHostState(0, card, saved) {
			t.Fatal("changed card inherited an older mixed configuration")
		}
	}
	delete(saved, packRuntimeKey)
	doc[0].Row["chat_metadata"] = encoded(saved)
	c.checkBranch(doc, 0, false)
	if len(c.handlers) != 0 || !slices.Contains(c.issues, "pack_runtime_shape") {
		t.Fatal("missing ledger reset pack consumption")
	}
}
