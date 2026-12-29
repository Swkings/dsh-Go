package tavern

import (
	"bytes"
	"strings"
	"testing"
)

func TestPackEventStoryHost(t *testing.T) {
	host := storyFixture(t, ordinaryEventHost)
	host["extensions"].(storyObject)["dshgo"].(storyObject)["story"] = storyFixture(t, `{
		"outline":"private-outline","acts":[{"id":"dock","when":{"==":[{"var":"cargo"},6]}},{"id":"sea"}]}`)
	l, card, chat := directorLibrary(t, string(encoded(host)), "")
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	// The card owns a chapter and a state before the first binding exists.
	if first := eventStep(t, l, card, chat, "stop", false); first.Story["currentActId"] != "dock" || !stateEqual(first.Story["actTurns"], 1) {
		t.Fatal("missing prior chapter")
	}
	target := PackTarget{Kind: "global"}
	binding := addBound(t, l, target, turnStoryPack(t, l, "bell", "1", ordinaryEventRules))
	check := func(view DirectorState, act string, turns, cargo int) {
		t.Helper()
		if view.Story["valid"] != true || view.Story["currentActId"] != act || !stateEqual(view.Story["actTurns"], turns) || bytes.Contains(encoded(view), []byte("private-")) {
			t.Fatal("wrong chapter", view.Story)
		}
		assertEventState(t, l, card, chat, cargo)
	}
	check(eventStep(t, l, card, chat, "stop", false), "dock", 2, 2)
	grantOrdinaryEvents(t, l, card, chat)
	planPackEvent(t, l, card, chat, 1, proposeBell)
	check(eventStep(t, l, card, chat, "length", false), "dock", 2, 2)
	advanced := eventStep(t, l, card, chat, "stop", false)
	check(advanced, "sea", 0, 6)
	if !advanced.Stale || advanced.Events["consumed"] != 2 {
		t.Fatal("new chapter did not invalidate the plan", advanced.Events)
	}
	saved, stories := storyBranch(t, l, card, chat)
	if stories != 0 || saved[packConfigKey] == nil || saved[storyKey] == nil || saved[packRuntimeKey] == nil {
		t.Fatal("split or missing history")
	}
	history, err := l.Export(card, chat)
	if err != nil || bytes.Contains(history, []byte("private-outline")) {
		t.Fatal("exposed a private story", err)
	}
	imported, err := l.New(card, "", string(history))
	if err != nil {
		t.Fatal(err)
	}
	if other, err := l.Director(card, imported.ID); err != nil || other.Story["unresolved"] != true || other.PackStateEventsAvailable || stateRead(t, l, card, imported.ID).Writable {
		t.Fatal("portable id supplied a missing private configuration", err)
	}
	if _, err := l.SetDirectorPackStateEvents(card, chat, false, ""); err != nil {
		t.Fatal(err)
	}
	check(eventStep(t, l, card, chat, "stop", false), "sea", 1, 6)
	editBound(t, l, target, PackEdit{Kind: "remove", BindingID: binding})
	check(eventStep(t, l, card, chat, "stop", false), "sea", 2, 6)
	after, _ := storyBranch(t, l, card, chat)
	if !stateEqual(storyJSON(saved[packRuntimeKey]), storyJSON(after[packRuntimeKey])) {
		t.Fatal("withdrawal reset the event ledger")
	}
}

func TestPackEventStorySeparateBindings(t *testing.T) {
	l, card, chat := directorLibrary(t, directorCardJSON, "")
	target := PackTarget{Kind: "character", CardID: card}
	const story = `{"story":{"outline":"private-outline","acts":[{"id":"dock","maxTurns":3},{"id":"sea"}]}}`
	storyID := addBound(t, l, target, turnStoryPack(t, l, "voyage", "one", story))
	turnStoryPack(t, l, "voyage", "two", strings.Replace(story, "dock", "shore", 1))
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	send := func(act string, turns int) DirectorState {
		t.Helper()
		view := eventStep(t, l, card, chat, "stop", false)
		if view.Story["valid"] != true || view.Story["currentActId"] != act || !stateEqual(view.Story["actTurns"], turns) || bytes.Contains(encoded(view.Story), []byte("private-")) {
			t.Fatal("chapter progress lost", view.Story)
		}
		return view
	}
	send("dock", 1)
	eventID := addBound(t, l, target, turnStoryPack(t, l, "bell", "one", localPackEvents))
	if idle := send("dock", 2); idle.Events["consumed"] != 0 {
		t.Fatal("story delivered an unplanned event", idle.Events)
	}
	planPackEvent(t, l, card, chat, 1, proposeBell)
	if advanced := send("sea", 0); !advanced.Stale || advanced.Events["consumed"] != 2 {
		t.Fatal("missing combined event phase", advanced.Events)
	}
	before, _ := storyBranch(t, l, card, chat)
	editBound(t, l, target, PackEdit{Kind: "selectVersion", BindingID: storyID, PackVersion: "two"})
	if incompatible := send("sea", 0); incompatible.Events["executable"] != false {
		t.Fatal("new chapter adopted incompatible events")
	}
	after, _ := storyBranch(t, l, card, chat)
	if !bytes.Equal(before[packConfigKey], after[packConfigKey]) || !bytes.Equal(before[storyKey], after[storyKey]) {
		t.Fatal("reinterpreted a saved chapter")
	}
	editBound(t, l, target, PackEdit{Kind: "selectVersion", BindingID: storyID, PackVersion: "one"})
	planPackEvent(t, l, card, chat, 1, proposeBell)
	if restored := send("sea", 1); restored.Events["consumed"] != 3 || restored.Events["fired"] != 1 {
		t.Fatal("restored the wrong once domain", restored.Events)
	}
	editBound(t, l, target, PackEdit{Kind: "remove", BindingID: eventID})
	send("sea", 2)
}

func TestPackEventStoryIsolation(t *testing.T) {
	story := storyFixture(t, `{"story":{"acts":[{"id":"dock"}]}}`)
	a := eventPackSource(t, "a")
	b := packDefinitionSource{"b", storyObject{"dshgo": story}}
	public := storyFixture(t, ordinaryEventHost)["extensions"].(storyObject)["dshgo"].(storyObject)
	c := composePackEvents(public, stateConfigPacks("a", "b"), []packDefinitionSource{a, b})
	if c.native == nil || c.native.story == nil || len(c.handlers) != 2 {
		t.Fatal("public state and a bound story must use the state permission")
	}
	hidden := storyCopy(public).(storyObject)
	hidden["state"].(storyObject)["schema"].(storyObject)["x-dsh-hidden"] = true
	for _, host := range []storyObject{story, storyFixture(t, localPackEvents), hidden} {
		if c := composePackEvents(host, stateConfigPacks("a", "b"), []packDefinitionSource{a, b}); len(c.handlers) != 0 {
			t.Fatal("unsupported story override")
		}
	}
	a.manifest["dshgo"].(storyObject)["story"] = story["story"]
	// Equal text still belongs to the last active declaration. A shadowed
	// source without handlers need not be copied into the private snapshot.
	for _, sources := range [][]packDefinitionSource{{a, b}, {b, a}} {
		packs := stateConfigPacks(sources[0].bindingID, sources[1].bindingID)
		c := composePackEvents(nil, packs, sources)
		rows := c.snapshot(packs, sources).Bindings
		if len(c.handlers) != 2 || len(rows) == 0 || rows[len(rows)-1].BindingID != sources[1].bindingID ||
			rows[len(rows)-1].Story == nil || len(rows) == 2 && rows[0].Story != nil {
			t.Fatal("failed to retain just the winning story and active events")
		}
	}
	for _, raw := range []any{nil, storyObject{}, storyFixture(t, `{"acts":[{"id":""}]}`)} {
		story["story"] = raw
		if c := composePackEvents(nil, stateConfigPacks("a", "b"), []packDefinitionSource{a, b}); len(c.handlers) != 0 {
			t.Fatal("fell back to a shadowed story")
		}
	}
	packs := stateConfigPacks("a", "b")
	packs[0].Bindings[1].Enabled = false
	if c := composePackEvents(nil, packs, []packDefinitionSource{a, b}); len(c.handlers) != 2 {
		t.Fatal("an inactive story overrode the eligible declaration")
	}
}

func TestPackEventStoryAfterEvents(t *testing.T) {
	l, card, chat, binding := pendingPackPrompt(t)
	target := PackTarget{Kind: "character", CardID: card}
	addBound(t, l, target, turnStoryPack(t, l, "voyage", "one", `{"story":{"acts":[{"id":"dock"}]}}`))
	first := eventStep(t, l, card, chat, "stop", false)
	if first.Story["currentActId"] != "dock" || first.PackPromptsEnabled || first.Events["pending"] != 0 || first.Events["consumed"] != 2 {
		t.Fatal("new story reset the ledger or inherited a grant", first.Story, first.Events)
	}
	allowPackPrompts(t, l, card, chat)
	continued := eventStep(t, l, card, chat, "stop", false)
	if !stateEqual(continued.Story["actTurns"], 2) || continued.Events["pending"] != 0 {
		t.Fatal("previous permission revived")
	}
	saved, _ := storyBranch(t, l, card, chat)
	if !bytes.Contains(saved[packRuntimeKey], []byte(binding)) || !bytes.Contains(saved[packRuntimeKey], []byte("next {{user}}")) {
		t.Fatal("discarded unissued history")
	}
}

func TestPackEventStorySameBinding(t *testing.T) {
	l, card, chat := directorLibrary(t, directorCardJSON, "")
	target := PackTarget{Kind: "character", CardID: card}
	own := storyFixture(t, promptPackEvents)
	own["story"] = storyFixture(t, `{"outline":"private-outline","acts":[{"id":"dock","maxTurns":2},{"id":"sea"}]}`)
	rules := own["director"].(storyObject)["eventRules"].(storyObject)
	packRows(rules["rules"])[1]["once"] = true
	raw := string(encoded(own))
	binding := addBound(t, l, target, turnStoryPack(t, l, "voyage", "one", raw))
	turnStoryPack(t, l, "voyage", "two", raw)
	turnStoryPack(t, l, "voyage", "other", strings.Replace(raw, "dock", "shore", 1))
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	// Progress alone must freeze both declarations before the first proposal.
	first := eventStep(t, l, card, chat, "stop", false)
	if first.Story["currentActId"] != "dock" || first.Events["consumed"] != 0 || first.Events["handlers"] != 1 || first.PackPromptsEnabled {
		t.Fatal("missing chapter or implicit prompt permission", first.Story, first.Events)
	}
	path, _ := l.path(card, chat)
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := storyJSON(doc.storyState(doc.leaf())[packConfigKey]).(string)
	rows := doc[0].PackEvents[id].Bindings
	if len(rows) != 1 || rows[0].BindingID != binding || rows[0].Story == nil || rows[0].EventRules == nil {
		t.Fatal("split or incomplete snapshot")
	}
	reopened := &Library{dir: l.dir}
	t.Cleanup(reopened.Close)
	grant := allowPackPrompts(t, reopened, card, chat)
	planPackEvent(t, reopened, card, chat, 1, proposeBell)
	if partial := eventStep(t, reopened, card, chat, "length", false); partial.Events["consumed"] != 0 || !stateEqual(partial.Story["actTurns"], 1) {
		t.Fatal("truncated response committed changes")
	}
	advanced := eventStep(t, reopened, card, chat, "stop", false)
	if !advanced.Stale || advanced.Story["currentActId"] != "sea" || advanced.Events["pending"] != 1 || advanced.Events["consumed"] != 2 || advanced.Events["fired"] != 1 {
		t.Fatal("combined settlement", advanced.Story, advanced.Events)
	}
	history, err := reopened.Export(card, chat)
	if err != nil || bytes.Contains(history, []byte("private-outline")) || bytes.Contains(history, []byte(grant.PackPromptsRegistry)) {
		t.Fatal("export included a private definition or grant", err)
	}
	imported, err := reopened.New(card, "", string(history))
	if err != nil {
		t.Fatal(err)
	}
	if v, err := reopened.Director(card, imported.ID); err != nil || v.Story["unresolved"] != true || v.Events["executable"] != false || v.PackPromptsAvailable {
		t.Fatal("orphan config was reauthorized", err)
	}
	// Replacing the version invalidates the plan and delivery grant, but a
	// matching chapter fingerprint and binding keep progress and once history.
	planPackEvent(t, reopened, card, chat, 1, proposeBell)
	editBound(t, reopened, target, PackEdit{Kind: "selectVersion", BindingID: binding, PackVersion: "two"})
	if switched, err := reopened.Director(card, chat); err != nil || !switched.Stale || switched.PackPromptsEnabled || switched.Events["pending"] != 0 {
		t.Fatal("version retained an earlier authorization", err)
	}
	allowPackPrompts(t, reopened, card, chat)
	if idle := eventStep(t, reopened, card, chat, "stop", false); idle.Events["consumed"] != 2 || !stateEqual(idle.Story["actTurns"], 1) {
		t.Fatal("revived prior plan or lost progress")
	}
	planPackEvent(t, reopened, card, chat, 1, proposeBell)
	if next := eventStep(t, reopened, card, chat, "stop", false); next.Events["consumed"] != 3 || next.Events["pending"] != 1 {
		t.Fatal("reset once history or revived a revoked prompt", next.Events)
	}
	editBound(t, reopened, target, PackEdit{Kind: "selectVersion", BindingID: binding, PackVersion: "other"})
	if invalid := eventStep(t, reopened, card, chat, "stop", false); invalid.Events["executable"] != false || invalid.PackPromptsAvailable || !stateEqual(invalid.Story["actTurns"], 2) {
		t.Fatal("incompatible version adopted earlier story or permissions")
	}
}

func TestPackEventStoryOverride(t *testing.T) {
	l, card, chat := directorLibrary(t, directorCardJSON, "")
	target := PackTarget{Kind: "character", CardID: card}
	earlier := storyFixture(t, promptPackEvents)
	earlier["story"] = storyFixture(t, `{"outline":"private-shadow","acts":[{"id":"private-retired"}]}`)
	rules := earlier["director"].(storyObject)["eventRules"].(storyObject)
	packRows(rules["rules"])[1]["once"] = true
	later := storyFixture(t, localPackEvents)
	later["story"] = storyFixture(t, `{"acts":[{"id":"dock","maxTurns":2},{"id":"sea"}]}`)
	a := addBound(t, l, target, turnStoryPack(t, l, "early", "1", string(encoded(earlier))))
	b := addBound(t, l, target, turnStoryPack(t, l, "late", "1", string(encoded(later))))
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	grant := allowPackPrompts(t, l, card, chat)
	// The first binding still owns the targeted event and its pending prompt.
	planPackEvent(t, l, card, chat, 2, proposeBell)
	first := eventStep(t, l, card, chat, "stop", false)
	if first.Story["currentActId"] != "dock" || first.Events["consumed"] != 2 || first.Events["pending"] != 1 || first.Events["fired"] != 1 {
		t.Fatal("lost the effective chapter or a shadowed source's registry", first.Story, first.Events)
	}
	path, _ := l.path(card, chat)
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	before := doc.storyState(doc.leaf())
	id, _ := storyJSON(before[packConfigKey]).(string)
	rows := doc[0].PackEvents[id].Bindings
	if len(rows) != 2 || rows[0].BindingID != a || rows[0].EventRules == nil || rows[0].Story != nil ||
		rows[1].BindingID != b || rows[1].EventRules == nil || rows[1].Story == nil || bytes.Contains(encoded(doc), []byte("private-shadow")) {
		t.Fatal("archived a superseded story or omitted an active registry")
	}
	reopened := &Library{dir: l.dir}
	t.Cleanup(reopened.Close)
	planPackEvent(t, reopened, card, chat, 2, proposeBell)
	editBound(t, reopened, target, PackEdit{Kind: "reorder", BindingIDs: []string{b, a}})
	view, err := reopened.Director(card, chat)
	if err != nil || !view.Stale || view.PackPromptsAvailable || view.Events["executable"] != false || view.Story["currentActId"] != "dock" {
		t.Fatal("reorder reused a plan, prompt grant or incompatible chapter", err)
	}
	eventStep(t, reopened, card, chat, "stop", false)
	after, _ := storyBranch(t, reopened, card, chat)
	for _, key := range []string{packConfigKey, storyKey, packRuntimeKey} {
		if !bytes.Equal(before[key], after[key]) {
			t.Fatal("incompatible chapter mutated history", key)
		}
	}
	editBound(t, reopened, target, PackEdit{Kind: "reorder", BindingIDs: []string{a, b}})
	view, err = reopened.Director(card, chat)
	if err != nil || !view.PackPromptsAvailable || view.PackPromptsEnabled || view.PackPromptsRegistry == grant.PackPromptsRegistry {
		t.Fatal("rollback revived a previous permission", err)
	}
	allowPackPrompts(t, reopened, card, chat)
	planPackEvent(t, reopened, card, chat, 2, proposeBell)
	next := eventStep(t, reopened, card, chat, "stop", false)
	if next.Story["currentActId"] != "sea" || next.Events["consumed"] != 3 || next.Events["pending"] != 1 || next.Events["fired"] != 1 {
		t.Fatal("rollback lost progress, revived a prompt or repeated a once event", next.Story, next.Events)
	}
	editBound(t, reopened, target, PackEdit{Kind: "remove", BindingID: b})
	if old := eventStep(t, reopened, card, chat, "stop", false); old.Story["currentActId"] != "sea" || old.Events["executable"] != false || old.PackPromptsAvailable {
		t.Fatal("withdrawing the winner revived an incompatible story")
	}
}
