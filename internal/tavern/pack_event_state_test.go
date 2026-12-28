package tavern

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

const ordinaryEventHost = `{"name":"Guide","first_mes":"Welcome","extensions":{"dshgo":{"v":1,"state":{
 "schema":{"type":"object","properties":{
 "cargo":{"type":"integer","default":1},"locked":{"type":"integer","default":7,"x-dsh-by":["user"]}}},
 "rules":[{"id":"dawn","once":true,"when":true,"do":[
 {"type":"state","ops":[{"op":"add","path":"/cargo","value":1,"why":"dawn"}]},
 {"type":"notice","text":"host notice"}]}]}}}}`

const ordinaryEventRules = `{"director":{"eventRules":{"v":1,"rules":[
 {"id":"private-mixed","name":"bell","once":true,"when":{">=":[{"var":"cargo"},2]},
 "expect":[{"path":"/locked","exists":true,"value":7}],
 "do":[{"type":"state","ops":[
   {"op":"add","path":"/cargo","value":3,"why":"private-load"},
   {"op":"set","path":"/locked","value":8,"why":"private-denied"}]},
 {"type":"notice","text":"arrived"}]},
 {"id":"private-plain","name":"bell","when":true,
 "do":[{"type":"state","ops":[{"op":"add","path":"/cargo","value":1,"why":"private-state"}]}]}
]}}}`

func grantOrdinaryEvents(t *testing.T, l *Library, card, chat string) DirectorState {
	t.Helper()
	before, err := l.Director(card, chat)
	if err != nil || !before.PackStateEventsAvailable || before.PackStateEventsRegistry == "" {
		t.Fatal("unavailable host", err, before.Events)
	}
	after, err := l.SetDirectorPackStateEvents(card, chat, true, before.PackStateEventsRegistry)
	if err != nil || !after.PackStateEventsEnabled || after.PackStateEventsRegistry != before.PackStateEventsRegistry || before.Enabled != after.Enabled {
		t.Fatal("state authority failed", err)
	}
	return after
}

func assertEventState(t *testing.T, l *Library, card, chat string, cargo int) StateSnapshot {
	t.Helper()
	s := stateRead(t, l, card, chat)
	if !s.Writable || !stateEqual(s.Values, storyObject{"cargo": cargo, "locked": 7}) || bytes.Contains(encoded(s), []byte("private-")) || bytes.Contains(encoded(s), []byte("{{user}}")) {
		t.Fatal("unexpected state or private effect", cargo, s.Values, s.Issues)
	}
	return s
}

func TestPackEventStateTurn(t *testing.T) {
	l, card, chat := directorLibrary(t, ordinaryEventHost, "")
	scope := PackTarget{Kind: "chat", CardID: card, ChatID: chat}
	binding := addBound(t, l, scope, turnStoryPack(t, l, "bells", "1", ordinaryEventRules))
	before, err := l.Director(card, chat)
	if err != nil || !before.PackStateEventsAvailable || before.PackStateEventsEnabled || before.Events["handlers"] != 0 {
		t.Fatal("grant not required", err)
	}
	if _, err := l.SetDirectorPackStateEvents(card, chat, true, ""); !errors.Is(err, errPackStateStale) {
		t.Fatal("accepted stale review", err)
	}
	grantOrdinaryEvents(t, l, card, chat)
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	planPackEvent(t, l, card, chat, 1, proposeBell)
	eventStep(t, l, card, chat, "length", false)
	assertEventState(t, l, card, chat, 1)
	got := eventStep(t, l, card, chat, "stop", false)
	if got.Events["consumed"] != 2 || got.Events["fired"] != 1 || got.Story != nil {
		t.Fatal("event or story status", got.Events, got.Story)
	}
	first := assertEventState(t, l, card, chat, 6)
	view, err := l.Bindings(scope)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := l.PreviewBindings(scope, view.Token, nil)
	if err != nil || preview.Composition == nil || preview.Composition.State == nil || len(preview.Composition.State.Issues) != 0 ||
		preview.Composition.Events == nil || preview.Composition.Events.Handlers != 2 || bytes.Contains(encoded(preview.Composition.Events), []byte("private-")) {
		t.Fatal("state or event preview rejected the verified branch", err, preview.Composition)
	}
	eventStep(t, l, card, chat, "stop", false)
	assertEventState(t, l, card, chat, 6)
	planPackEvent(t, l, card, chat, 1, proposeBell)
	after := eventStep(t, l, card, chat, "stop", false)
	if after.Events["consumed"] != 3 {
		t.Fatal("state-only event did not commit", after.Events)
	}
	assertEventState(t, l, card, chat, 7)
	if _, err := l.Change(card, chat, first.NodeID+1, "branch", "other course"); err != nil {
		t.Fatal(err)
	}
	assertEventState(t, l, card, chat, 6)
	editBound(t, l, scope, PackEdit{Kind: "remove", BindingID: binding})
	v := assertEventState(t, l, card, chat, 6)
	edit, err := l.SetStateValue(card, chat, v.Revision, "/cargo", "20")
	if err != nil || !edit.Applied {
		t.Fatal("host state locked by withdrawal", err)
	}
	eventStep(t, l, card, chat, "stop", false)
	assertEventState(t, l, card, chat, 20)
}

func TestPackEventStateAuthority(t *testing.T) {
	for _, tc := range []struct{ name, card, history string }{
		{"missing value", ordinaryEventHost, "{}\n" + `{"mes":"old"}`},
		{"hidden", strings.Replace(ordinaryEventHost, `"default":7`, `"default":7,"x-dsh-hidden":true`, 1), ""},
		{"secret", strings.Replace(ordinaryEventHost, `"v":1`, `"v":1,"director":{"secretSlots":{}}`, 1), ""},
		{"invalid story", strings.Replace(stateTurnCard, `"id":"sea"`, `"id":"port"`, 1), ""},
		{"invalid history", ordinaryEventHost, "{}\n" + `{"mes":"old","extra":{"dshgo":{"tavernState":{"dshgoPackDefinitionConfigId":"unknown","messageVariables":{"dshgo":{"cargo":3,"locked":7}}}}}}`},
		{"private value", ordinaryEventHost, "{}\n" + `{"mes":"old","extra":{"dshgo":{"tavernState":{"messageVariables":{"dshgo":{"cargo":3,"locked":7,"other":"unshared"}}}}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, card, chat := directorLibrary(t, tc.card, tc.history)
			addBound(t, l, PackTarget{Kind: "global"}, turnStoryPack(t, l, "bells", "1", ordinaryEventRules))
			if s, err := l.Director(card, chat); err != nil || s.PackStateEventsAvailable || s.PackStateEventsEnabled {
				t.Fatal("exposed an unauthorized capability", err)
			}
			if _, err := l.SetDirectorPackStateEvents(card, chat, true, "any"); err != errPackStateUnavailable && err != errDirectorProtected {
				t.Fatal("accepted an unsupported host", err)
			}
		})
	}
}

func TestPackEventStateAutomation(t *testing.T) {
	l, card, chat := directorLibrary(t, ordinaryEventHost, "")
	target := PackTarget{Kind: "global"}
	id := addBound(t, l, target, turnStoryPack(t, l, "bells", "1", ordinaryEventRules))
	grantOrdinaryEvents(t, l, card, chat)
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	planPackEvent(t, l, card, chat, 1, proposeBell)
	toggle := func(enabled bool) {
		t.Helper()
		if _, err := l.SetStateEnabled(card, chat, stateRead(t, l, card, chat).Revision, enabled); err != nil {
			t.Fatal(err)
		}
	}
	toggle(false)
	if s := eventStep(t, l, card, chat, "stop", false); s.PackStateEventsAvailable || s.Events["handlers"] != 0 {
		t.Fatal("disabled automation ran events")
	}
	assertEventState(t, l, card, chat, 1)
	toggle(true)
	planPackEvent(t, l, card, chat, 1, proposeBell)
	model := directorMain(t, func(w http.ResponseWriter, rows []Message) {
		if bytes.Contains(encoded(rows), []byte("private-")) {
			t.Error("planner-only data reached main model")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: "+`{"choices":[{"delta":{"content":"reply"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	})
	before, err := l.Export(card, chat)
	if err != nil {
		t.Fatal(err)
	}
	_, err = l.Generate(t.Context(), card, chat, "go", model, Channel{}, func(string) {
		if _, err := l.SetDirectorPackStateEvents(card, chat, false, ""); err != errShelfBusy {
			t.Fatal("changed in-flight grant", err)
		}
		editBound(t, l, target, PackEdit{Kind: "remove", BindingID: id})
	})
	if !errors.Is(err, errPackRevision) {
		t.Fatal("withdrawal accepted", err)
	}
	if after, err := l.Export(card, chat); err != nil || !bytes.Equal(after, before) {
		t.Fatal("partial state commit", err)
	}
	assertEventState(t, l, card, chat, 1)
}

func TestPackEventStateAndPromptGrants(t *testing.T) {
	l, card, chat := directorLibrary(t, ordinaryEventHost, "")
	rules := strings.Replace(ordinaryEventRules, `"text":"arrived"}`, `"text":"arrived"},{"type":"prompt","text":"next {{user}}"}`, 1)
	scope := PackTarget{Kind: "character", CardID: card}
	binding := addBound(t, l, scope, turnStoryPack(t, l, "bells", "1", rules))
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	enabled := grantOrdinaryEvents(t, l, card, chat)
	if !enabled.PackPromptsAvailable || enabled.PackPromptsEnabled || enabled.Events["handlers"] != 1 {
		t.Fatal("partial prompt handler admitted", enabled.Events)
	}
	planPackEvent(t, l, card, chat, 1, proposeBell)
	eventStep(t, l, card, chat, "stop", false)
	assertEventState(t, l, card, chat, 3)
	allowPackPrompts(t, l, card, chat)
	planPackEvent(t, l, card, chat, 1, proposeBell)
	if next := eventStep(t, l, card, chat, "stop", false); next.Events["pending"] != 1 {
		t.Fatal("missing prompt", next.Events)
	}
	assertEventState(t, l, card, chat, 7)
	if next, err := l.SetDirectorPackStateEvents(card, chat, false, ""); err != nil || !next.Stale || next.PackPromptsEnabled || next.PackStateEventsEnabled {
		t.Fatal("revoke", err)
	}
	grantOrdinaryEvents(t, l, card, chat)
	if next := allowPackPrompts(t, l, card, chat); !next.Stale || next.Events["pending"] != 0 {
		t.Fatal("regrant revived an old plan or prompt")
	}
	eventStep(t, l, card, chat, "stop", false)
	assertEventState(t, l, card, chat, 7)
	editBound(t, l, scope, PackEdit{Kind: "resetOnce", BindingID: binding})
	if _, err := l.SetDirectorPackStateEvents(card, chat, true, enabled.PackStateEventsRegistry); err != errPackStateStale {
		t.Fatal("expired registry", err)
	}
}

func TestPackEventStateToolAndNoOp(t *testing.T) {
	l, card, chat := directorLibrary(t, ordinaryEventHost, "")
	const events = `{"director":{"eventRules":{"v":1,"rules":[
		{"id":"no-op","name":"bell","when":{"==":[{"var":"cargo"},5]},"once":true,
		 "do":[{"type":"state","ops":[{"op":"set","path":"/cargo","value":5,"why":"same"}]}]},
		{"id":"denied","name":"bell","when":true,
		 "do":[{"type":"state","ops":[{"op":"set","path":"/locked","value":9,"why":"no"}]}]}
	]}}}`
	addBound(t, l, PackTarget{Kind: "global"}, turnStoryPack(t, l, "bells", "1", events))
	grantOrdinaryEvents(t, l, card, chat)
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	planPackEvent(t, l, card, chat, 1, proposeBell)
	model := directorMain(t, func(w http.ResponseWriter, _ []Message) {
		const ops = `{"ops":[{"op":"set","path":"/cargo","value":4,"why":"sail"}]}`
		io.WriteString(w, directMessage(stateWireCall("model", ops)))
	})
	if _, err := l.Generate(t.Context(), card, chat, "go", model, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	assertEventState(t, l, card, chat, 5)
	if s, err := l.Director(card, chat); err != nil || s.Events["consumed"] != 1 || s.Events["fired"] != 1 {
		t.Fatal("accepted no-op and denied write shared a receipt", err, s.Events)
	}
}
