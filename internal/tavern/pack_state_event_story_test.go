package tavern

import (
	"bytes"
	"strings"
	"testing"
)

const cargoStory = `{"story":{"outline":"private-itinerary","acts":[{"id":"dock","when":{"==":[{"var":"cargo"},6]}},{"id":"sea"}]}}`

func TestPackStateEventStoryExistingBranch(t *testing.T) {
	l, card, chat := directorLibrary(t, ordinaryEventHost, "")
	global := PackTarget{Kind: "global"}
	addBound(t, l, global, turnStoryPack(t, l, "voyage", "1", cargoStory))
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	// The ordinary public state and the story already have a joint
	// snapshot. Attaching or removing an event must not reset either one.
	before := eventStep(t, l, card, chat, "stop", false)
	if before.Story["currentActId"] != "dock" || !stateEqual(before.Story["actTurns"], 1) {
		t.Fatal("missing progress before binding")
	}
	assertEventState(t, l, card, chat, 2)
	target := PackTarget{Kind: "chat", CardID: card, ChatID: chat}
	binding := addBound(t, l, target, turnStoryPack(t, l, "bells", "1", ordinaryEventRules))
	reopened := &Library{dir: l.dir}
	t.Cleanup(reopened.Close)
	v, err := reopened.Director(card, chat)
	if err != nil || !v.PackStateEventsAvailable || v.PackStateEventsEnabled || v.Events["handlers"] != 0 || v.Story["currentActId"] != "dock" {
		t.Fatal("unavailable chapter or implicit permission", err)
	}
	assertEventState(t, reopened, card, chat, 2)
	grantOrdinaryEvents(t, reopened, card, chat)
	planPackEvent(t, reopened, card, chat, 1, proposeBell)
	if _, err := reopened.SetDirectorPackStateEvents(card, chat, false, ""); err != nil {
		t.Fatal(err)
	}
	paused := eventStep(t, reopened, card, chat, "stop", false)
	if paused.Story["currentActId"] != "dock" || !stateEqual(paused.Story["actTurns"], 2) || paused.Events["consumed"] != 0 {
		t.Fatal("revoked event moved the story or froze the chapter")
	}
	assertEventState(t, reopened, card, chat, 2)
	grantOrdinaryEvents(t, reopened, card, chat)
	planPackEvent(t, reopened, card, chat, 1, proposeBell)
	if v := eventStep(t, reopened, card, chat, "length", false); v.Story["currentActId"] != "dock" || !stateEqual(v.Story["actTurns"], 2) {
		t.Fatal("partial reply advanced chapter")
	}
	next := eventStep(t, reopened, card, chat, "stop", false)
	if !next.Stale || next.Story["currentActId"] != "sea" || next.Events["consumed"] != 2 {
		t.Fatal("chapter missed the final event value")
	}
	planPackEvent(t, reopened, card, chat, 1, proposeBell)
	automation := func(enabled bool) {
		t.Helper()
		s := assertEventState(t, reopened, card, chat, 6)
		if _, err := reopened.SetStateEnabled(card, chat, s.Revision, enabled); err != nil {
			t.Fatal(err)
		}
	}
	automation(false)
	paused = eventStep(t, reopened, card, chat, "stop", false)
	if paused.PackStateEventsAvailable || paused.Events["consumed"] != 2 || !stateEqual(paused.Story["actTurns"], 1) {
		t.Fatal("paused updates ran an event or stopped story evaluation on the saved value")
	}
	automation(true)
	editBound(t, reopened, target, PackEdit{Kind: "remove", BindingID: binding})
	v = eventStep(t, reopened, card, chat, "stop", false)
	if v.PackStateEventsAvailable || v.Story["currentActId"] != "sea" || !stateEqual(v.Story["actTurns"], 2) {
		t.Fatal("withdrawal lost progress")
	}
	s := assertEventState(t, reopened, card, chat, 6)
	edit, err := reopened.SetStateValue(card, chat, s.Revision, "/cargo", "8")
	if err != nil || !edit.Applied {
		t.Fatal("ordinary public state became read-only", err)
	}
	assertEventState(t, reopened, card, chat, 8)
}

func TestPackStateEventStoryVersion(t *testing.T) {
	l, card, _ := directorLibrary(t, directorCardJSON, "")
	addBound(t, l, PackTarget{Kind: "global"}, installNativeEvents(t, l, "1"))
	scope := PackTarget{Kind: "character", CardID: card}
	owner := addBound(t, l, scope, turnStoryPack(t, l, "voyage", "1", cargoStory))
	turnStoryPack(t, l, "voyage", "2", strings.Replace(cargoStory, "dock", "pier", 1))
	chat, err := l.New(card, "Guest", "")
	if err != nil {
		t.Fatal(err)
	}
	id := chat.ID
	if _, err = l.SetDirector(card, id, true, 100); err != nil {
		t.Fatal(err)
	}
	grant := grantOrdinaryEvents(t, l, card, id)
	allowPackPrompts(t, l, card, id)
	planPackEvent(t, l, card, id, 1, proposeBell)
	first := eventStep(t, l, card, id, "stop", false)
	if first.Story["currentActId"] != "sea" || first.Events["pending"] != 1 || first.Events["consumed"] != 2 {
		t.Fatal("missing story, event or pending prompt")
	}
	assertEventState(t, l, card, id, 6)
	path, _ := l.path(card, id)
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	saved := doc.storyState(doc.leaf())
	snapshot := doc[0].PackStates[storyJSON(saved[packConfigKey]).(string)]
	if snapshot.Story == nil || len(snapshot.Bindings) != 2 || snapshot.Bindings[0].EventRules == nil || len(doc[0].PackStories)+len(doc[0].PackEvents) != 0 {
		t.Fatal("story and event did not share the state snapshot")
	}
	planPackEvent(t, l, card, id, 1, proposeBell)
	change := func(version string) DirectorState {
		t.Helper()
		editBound(t, l, scope, PackEdit{Kind: "selectVersion", BindingID: owner, PackVersion: version})
		v, err := l.Director(card, id)
		// A paused grant stays revocable on other branches of the chat.
		if err != nil || !v.Stale || v.PackPromptsAvailable || v.Events["executable"] != false || v.Events["pending"] != 0 || v.Story["currentActId"] != "sea" {
			t.Fatal("previous plan or authority survived a version change", err)
		}
		return v
	}
	if change("2").PackStateEventsAvailable || stateRead(t, l, card, id).Writable {
		t.Fatal("unrelated story adopted progress")
	}
	eventStep(t, l, card, id, "stop", false)
	after, _ := storyBranch(t, l, card, id)
	for _, key := range []string{storyKey, packConfigKey, "messageVariables", "dshgoStateRuntime"} {
		if !bytes.Equal(saved[key], after[key]) {
			t.Fatal("incompatible branch changed", key)
		}
	}
	if v := change("1"); !v.PackStateEventsAvailable || v.PackStateEventsEnabled || v.PackStateEventsRegistry == grant.PackStateEventsRegistry {
		t.Fatal("restoring story failed to require a fresh grant")
	}
	assertEventState(t, l, card, id, 6)
	grantOrdinaryEvents(t, l, card, id)
	allowPackPrompts(t, l, card, id)
	planPackEvent(t, l, card, id, 1, proposeBell)
	next := eventStep(t, l, card, id, "stop", false)
	if next.Story["currentActId"] != "sea" || !stateEqual(next.Story["actTurns"], 1) || next.Events["consumed"] != 3 || next.Events["pending"] != 0 {
		t.Fatal("replayed the once handler or its prompt")
	}
	assertEventState(t, l, card, id, 7)
	out, err := l.Export(card, id)
	if err != nil || bytes.Contains(out, []byte("private-itinerary")) || bytes.Contains(out, []byte(grant.PackStateEventsRegistry)) {
		t.Fatal("snapshot or grant escaped into shared history", err)
	}
}
