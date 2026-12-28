package tavern

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"slices"
	"testing"
)

func nativeEventManifest(t *testing.T, version string) storyObject {
	t.Helper()
	own := storyFixture(t, ordinaryEventRules)
	host := storyFixture(t, ordinaryEventHost)["extensions"].(storyObject)["dshgo"].(storyObject)
	state := host["state"].(storyObject)
	// An ordinary rule and an event handler may have the same id.
	packRows(state["rules"])[0]["id"] = "private-mixed"
	own["state"] = state
	return storyObject{"formatVersion": 1, "packId": "bells", "packVersion": version, "dshgo": own,
		"schemaPatches": []any{storyObject{"path": "", "node": state["schema"]}}}
}

func removeEventRoot(m storyObject) {
	delete(m, "schemaPatches")
	delete(m["dshgo"].(storyObject)["state"].(storyObject), "schema")
}

func installNativeEvents(t *testing.T, l *Library, version string) PackVersion {
	t.Helper()
	m := nativeEventManifest(t, version)
	rules := m["dshgo"].(storyObject)["director"].(storyObject)["eventRules"].(storyObject)["rules"]
	first := packRows(rules)[0]
	first["do"] = append(first["do"].([]any), storyObject{"type": "prompt", "text": "next {{user}}"})
	m["resources"] = []any{storyObject{"kind": "lorebook", "localId": "world", "path": "world.json",
		"entries": []any{storyObject{"localId": "port", "pointer": "/entries/0"}}}}
	const book = `{"entries":{"0":{"uid":0,"constant":true,"content":"HARBOR","sticky":5}}}`
	raw, err := encodePack(m, map[string][]byte{"world.json": []byte(book)})
	if err != nil {
		t.Fatal(err)
	}
	got, err := l.ImportPack(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	return got.Version
}

func TestPackStateEventProtection(t *testing.T) {
	packs := stateConfigPacks("root", "book")
	compose := func(m, other storyObject) *packStateConfig {
		return composePackStateConfig(nil, packs, []packDefinitionSource{{"book", other}, {"root", m}}, false)
	}
	for _, bad := range []string{"hidden", "secret", "reference", "story", "other", "mismatch"} {
		m, other := nativeEventManifest(t, "1"), storyObject{}
		own := m["dshgo"].(storyObject)
		switch bad {
		case "hidden":
			packRows(m["schemaPatches"])[0]["node"].(storyObject)["properties"].(storyObject)["cargo"].(storyObject)["x-dsh-hidden"] = true
		case "secret":
			own["director"].(storyObject)["secretSlots"] = []any{}
		case "reference":
			m["references"] = []any{storyObject{"pointer": "/director/eventRules/rules/0/name", "kind": "event", "source": "book"}}
		case "story":
			own["story"] = storyObject{}
		case "other":
			other = nativeEventManifest(t, "2")
		case "mismatch":
			own["state"].(storyObject)["schema"] = storyObject{"type": "string"}
		}
		if cfg := compose(m, other); cfg.id != "" || cfg.nativeEvents() != nil {
			t.Fatal("unsafe registry", bad)
		}
	}
	cfg := compose(nativeEventManifest(t, "1"), storyObject{})
	doc := tree{{Row: fields{}}}
	saved := fields{"messageVariables": encoded(storyObject{"dshgo": storyObject{"cargo": 1, "locked": 7}})}
	cfg.adopt(doc, saved)
	doc[0].Row["chat_metadata"] = encoded(saved)
	if cfg.nativeEvents().stateRegistry(doc, 0) == "" {
		t.Fatal("missing registry")
	}
	packs[0].Bindings[0].PackRef.InstalledPackID = "different"
	if compose(nativeEventManifest(t, "1"), storyObject{}).nativeEvents().stateRegistry(doc, 0) != "" {
		t.Fatal("different source admitted")
	}
	s := doc[0].PackStates[cfg.id]
	s.Bindings[1].EventRules = encoded(storyObject{})
	if _, ok := doc.savedPackEvents(0); ok || cfg.nativeEvents().stateRegistry(doc, 0) != "" {
		t.Fatal("altered source admitted")
	}
}

func TestPackStateEventCommit(t *testing.T) {
	l, card, old := directorLibrary(t, directorCardJSON, "")
	scope := PackTarget{Kind: "character", CardID: card}
	addBound(t, l, PackTarget{Kind: "global"}, boundFixture(t, l, "outpost", "LIGHTHOUSE", `{"findRegex":"never","replaceString":"inert","placement":[1]}`))
	version := installNativeEvents(t, l, "1")
	binding := addBound(t, l, scope, version)
	if v, err := l.Director(card, old); err != nil || v.PackStateEventsAvailable || stateRead(t, l, card, old).Writable {
		t.Fatal("existing branch silently initialized", err)
	}
	chat, err := l.New(card, "Guest", "")
	if err != nil {
		t.Fatal(err)
	}
	id := chat.ID
	assertEventState(t, l, card, id, 1)
	if before, err := l.SetDirector(card, id, true, 100); err != nil || before.PackStateEventsEnabled || before.PackPromptsAvailable || before.Events["handlers"] != 0 {
		t.Fatal("implicit permission", err, before.Events)
	}
	granted := grantOrdinaryEvents(t, l, card, id)
	if granted.Events["handlers"] != 1 || granted.PackPromptsEnabled {
		t.Fatal("prompt not isolated", granted.Events)
	}
	allowPackPrompts(t, l, card, id)
	planPackEvent(t, l, card, id, 1, proposeBell)
	eventStep(t, l, card, id, "length", false)
	assertEventState(t, l, card, id, 1)
	after := eventStep(t, l, card, id, "stop", false)
	if after.Events["consumed"] != 2 || after.Events["fired"] != 1 || after.Events["pending"] != 1 || !slices.Equal(after.Events["notices"].([]string), []string{"arrived"}) {
		t.Fatal("event settlement", after.Events)
	}
	first := assertEventState(t, l, card, id, 6)
	path, _ := l.path(card, id)
	doc, err := readTree(path)
	if err != nil || len(doc[0].PackStates) != 1 || len(doc[0].PackEvents) != 0 {
		t.Fatal("not a single state snapshot", err)
	}
	saved := doc[doc.leaf()].macroState()
	root := storyJSON(saved[packRuntimeKey]).(storyObject)
	domain := root["bindings"].(storyObject)[binding].(storyObject)
	if domain["worldInfo"] == nil || !stateEqual(domain["rules"], []any{"private-mixed"}) ||
		!stateEqual(domain["events"].(storyObject)["once"], []any{"private-mixed"}) {
		t.Fatal("world timers, ordinary rules and events did not share a ledger")
	}
	target := PackTarget{Kind: "chat", CardID: card, ChatID: id}
	view, err := l.Bindings(target)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := l.PreviewBindings(target, view.Token, nil)
	if err != nil || preview.Composition == nil || preview.Composition.State == nil || preview.Composition.State.Rules != 1 ||
		preview.Composition.Events == nil || preview.Composition.Events.Handlers != 2 || bytes.Contains(encoded(preview.Composition), []byte("private-")) {
		t.Fatal("binding preview", err, preview.Composition)
	}
	raw, err := l.Export(card, id)
	if err != nil || bytes.Contains(raw, []byte("EventRules")) || bytes.Contains(raw, []byte("schemaPatches")) ||
		bytes.Contains(raw, []byte(granted.PackStateEventsRegistry)) {
		t.Fatal("private declaration or permission exported", err)
	}
	imported, err := l.New(card, "Guest", string(raw))
	if err != nil {
		t.Fatal(err)
	}
	if v, err := l.Director(card, imported.ID); err != nil || v.PackStateEventsAvailable || stateRead(t, l, card, imported.ID).Writable {
		t.Fatal("unverified portable state admitted", err)
	}
	planPackEvent(t, l, card, id, 1, proposeBell)
	next := eventStep(t, l, card, id, "stop", true)
	if next.Events["consumed"] != 3 || next.Events["pending"] != 0 {
		t.Fatal("repeated once handler", next.Events)
	}
	assertEventState(t, l, card, id, 7)
	if _, err := l.Change(card, id, first.NodeID+1, "branch", "return"); err != nil {
		t.Fatal(err)
	}
	assertEventState(t, l, card, id, 6)
	if d, err := l.SetDirectorPackStateEvents(card, id, false, ""); err != nil || d.PackPromptsEnabled || d.Events["pending"] != 0 {
		t.Fatal("revoked prompt", err)
	}
	grantOrdinaryEvents(t, l, card, id)
	allowPackPrompts(t, l, card, id)
	eventStep(t, l, card, id, "stop", false)
	assertEventState(t, l, card, id, 6)
}

func TestPackStateEventVersion(t *testing.T) {
	l, card, _ := directorLibrary(t, directorCardJSON, "")
	scope := PackTarget{Kind: "global"}
	binding := addBound(t, l, scope, installNativeEvents(t, l, "1"))
	installNativeEvents(t, l, "2")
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
	model := directorMain(t, func(w http.ResponseWriter, _ []Message) {
		io.WriteString(w, directMessage(stateWireCall("model", `{"ops":[{"op":"set","path":"/cargo","value":4,"why":"dock"}]}`)))
	})
	if _, err := l.Generate(t.Context(), card, id, "go", model, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	first := assertEventState(t, l, card, id, 9)
	planPackEvent(t, l, card, id, 1, proposeBell)
	editBound(t, l, scope, PackEdit{Kind: "selectVersion", BindingID: binding, PackVersion: "2"})
	d, err := l.Director(card, id)
	if err != nil || !d.Stale || !d.PackStateEventsAvailable || d.PackStateEventsEnabled || d.PackPromptsAvailable || d.Events["pending"] != 0 {
		t.Fatal("version reused permission or plan", err, d.Events)
	}
	if _, err := l.SetStateValue(card, id, first.Revision, "/cargo", "20"); err == nil {
		t.Fatal("accepted stale edit")
	}
	eventStep(t, l, card, id, "stop", false)
	v := assertEventState(t, l, card, id, 9)
	edit, err := l.SetStateValue(card, id, v.Revision, "/cargo", "20")
	if err != nil || !edit.Applied {
		t.Fatal("manual edit blocked", err)
	}
	assertEventState(t, l, card, id, 20)
	grantOrdinaryEvents(t, l, card, id)
	allowPackPrompts(t, l, card, id)
	planPackEvent(t, l, card, id, 1, proposeBell)
	eventStep(t, l, card, id, "stop", false)
	v = assertEventState(t, l, card, id, 21)
	if _, err := l.SetStateEnabled(card, id, v.Revision, false); err != nil {
		t.Fatal(err)
	}
	if d, err := l.Director(card, id); err != nil || d.PackStateEventsAvailable || d.Events["handlers"] != 0 {
		t.Fatal("disabled state accepted events", err)
	}
	eventStep(t, l, card, id, "stop", false)
	v = assertEventState(t, l, card, id, 21)
	if _, err := l.SetStateEnabled(card, id, v.Revision, true); err != nil {
		t.Fatal(err)
	}
	planPackEvent(t, l, card, id, 1, proposeBell)
	editBound(t, l, scope, PackEdit{Kind: "resetOnce", BindingID: binding})
	if _, err := l.SetDirectorPackStateEvents(card, id, true, d.PackStateEventsRegistry); !errors.Is(err, errPackStateStale) {
		t.Fatal("old epoch permission", err)
	}
	grantOrdinaryEvents(t, l, card, id)
	allowPackPrompts(t, l, card, id)
	planPackEvent(t, l, card, id, 1, proposeBell)
	eventStep(t, l, card, id, "stop", false)
	assertEventState(t, l, card, id, 26)
	editBound(t, l, scope, PackEdit{Kind: "remove", BindingID: binding})
	if s := stateRead(t, l, card, id); s.Writable || !stateEqual(s.Values, storyObject{"cargo": 26, "locked": 7}) {
		t.Fatal("withdrawn state lost or writable")
	}
}
