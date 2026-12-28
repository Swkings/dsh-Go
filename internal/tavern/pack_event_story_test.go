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
	for _, host := range []storyObject{story, storyFixture(t, localPackEvents), storyFixture(t, ordinaryEventHost)["extensions"].(storyObject)["dshgo"].(storyObject)} {
		if c := composePackEvents(host, stateConfigPacks("a", "b"), []packDefinitionSource{a, b}); len(c.handlers) != 0 {
			t.Fatal("unsupported story override")
		}
	}
	a.manifest["dshgo"].(storyObject)["story"] = story["story"]
	if c := composePackEvents(nil, stateConfigPacks("a"), []packDefinitionSource{a}); len(c.handlers) != 0 {
		t.Fatal("same-source story acquired a handler")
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
