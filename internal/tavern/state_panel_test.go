package tavern

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

const counterCard = `{"name":"Courier","first_mes":"welcome","alternate_greetings":["hello"],"extensions":{"dshgo":{"v":1,"state":{
"schema":{"type":"object","properties":{
"count":{"type":"integer","default":0,"x-dsh-step":5,"x-dsh-pin":true},
"twice":{"type":"integer","x-dsh-derive":{"*":[{"var":"count"},2]}},
"private":{"type":"string","default":"quiet","x-dsh-hidden":true}}},
"rules":[{"id":"badge","once":true,"when":{">=":[{"var":"count"},4]},"do":[{"type":"notice","text":"badge earned"},{"type":"prompt","text":"next chapter"}]}]}}}}`

func stateRead(t *testing.T, l *Library, card, id string) StateSnapshot {
	t.Helper()
	v, err := l.State(card, id)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestStateLegacyPointers(t *testing.T) {
	l, card, id := directorLibrary(t, `{"name":"Guest","first_mes":"hello"}`, "")
	initial := stateRead(t, l, card, id)
	if !initial.Legacy || initial.ValueExists || initial.CanAutomate {
		t.Fatal(initial)
	}
	key := initial.Revision
	for _, item := range []struct {
		path, value string
		accept      bool
	}{
		{"", `{"a/b":{"~x":[1,true]},"01":"key","literal":"{{incglobalvar::x}}"}`, true},
		{"/a~1b/~0x/0", "null", true}, {"/01", `"new"`, true}, {"/a~1b/~0x/00", "4", false},
		{"/a~2b", "0", false}, {"/missing/y", "4", false}, {"", "[]", false},
	} {
		got, err := l.SetStateValue(card, id, key, item.path, item.value)
		if err != nil || got.Applied != item.accept || (key != got.Snapshot.Revision) != item.accept {
			t.Fatal(item, got, err)
		}
		key = got.Snapshot.Revision
	}
	if _, err := l.SetStateValue(card, id, key, "/value", "1 2"); !errors.Is(err, errStateInvalid) {
		t.Fatal(err)
	}
	values := savedLocal(t, l, card, id)
	if values.get("01") != "new" || values.get("literal") != "{{incglobalvar::x}}" || values.get("a/b") != `{"~x":[null,true]}` {
		t.Fatal(values)
	}
	if globals, err := l.globalVars(); err != nil || len(globals) != 0 {
		t.Fatal("unexpected global mutation")
	}
}

func TestStatePanelReopenAndBranches(t *testing.T) {
	l, card, id := directorLibrary(t, counterCard, "")
	before := stateRead(t, l, card, id)
	if before.Legacy || !before.ValueExists || !before.Writable || !before.AutomaticEnabled ||
		!slices.Contains(before.HiddenPaths, "/private") || !slices.Contains(before.PinPaths, "/count") {
		t.Fatal(before)
	}
	got, err := l.SetStateValue(card, id, before.Revision, "/count", "999")
	if err != nil || !got.Applied || !got.Changed || len(got.Snapshot.Changes) != 2 || len(got.Snapshot.Effects) != 2 {
		t.Fatal(got, err)
	}
	fresh := &Library{dir: l.dir}
	v := stateRead(t, fresh, card, id)
	values := v.Values.(storyObject)
	if !stateEqual(values["count"], 5) || !stateEqual(values["twice"], 10) || v.Revision != got.Snapshot.Revision {
		t.Fatal(v)
	}
	bad, err := fresh.SetStateValue(card, id, v.Revision, "/twice", "8")
	if err != nil || bad.Applied || bad.Changed || bad.Snapshot.Revision != v.Revision || len(bad.Snapshot.Changes) != 2 {
		t.Fatal(bad, err)
	}
	same, err := fresh.SetStateValue(card, id, v.Revision, "/count", "5")
	if err != nil || !same.Applied || same.Changed || len(same.Snapshot.Changes) != 0 || len(same.Snapshot.Effects) != 0 {
		t.Fatal(same, err)
	}
	if _, err = fresh.Change(card, id, 2, "select", ""); err != nil {
		t.Fatal(err)
	}
	if _, err = fresh.SetStateValue(card, id, same.Snapshot.Revision, "/count", "4"); !errors.Is(err, errStateStale) {
		t.Fatal(err)
	}
	sibling := stateRead(t, fresh, card, id)
	if !stateEqual(sibling.Values.(storyObject)["count"], 0) {
		t.Fatal("sibling overwritten")
	}
	if _, err = fresh.Change(card, id, 1, "select", ""); err != nil {
		t.Fatal(err)
	}
	raw, err := fresh.Export(card, id)
	if err != nil || !bytes.Contains(raw, []byte("pendingPrompts")) {
		t.Fatal("missing pending prompt", err)
	}
	copyChat, err := fresh.New(card, "", string(raw))
	if err != nil {
		t.Fatal(err)
	}
	restored := stateRead(t, fresh, card, copyChat.ID)
	if !stateEqual(restored.Values, v.Values) {
		t.Fatal(restored)
	}
}

func TestStatePanelReadOnlyAndPreview(t *testing.T) {
	l, card, id := directorLibrary(t, counterCard, "{}\n"+`{"mes":"imported"}`)
	v := stateRead(t, l, card, id)
	if v.ValueExists || !v.InitialValuesAvailable || !slices.Contains(v.HiddenPaths, "/private") {
		t.Fatal(v)
	}
	path, _ := l.path(card, id)
	if _, err := os.Stat(path + ".tree"); !os.IsNotExist(err) {
		t.Fatal("read wrote defaults")
	}
	for _, def := range []string{`{"schema":null}`, `"invalid"`, `{"schema":{"allOf":[]}}`} {
		a, c, i := directorLibrary(t, fmt.Sprintf(`{"name":"Guide","first_mes":"start","extensions":{"dshgo":{"state":%s}}}`, def), "")
		s := stateRead(t, a, c, i)
		if s.Legacy || s.Writable || len(s.Issues) == 0 {
			t.Fatal(s)
		}
	}
	for _, raw := range []string{`"messageVariables":null`, `"dshgoStateRuntime":{"version":1,"firedRules":false}`, `"dshgoPackDefinitionConfigId":"old"`, `"dshgoSecretRuntime":{}`} {
		history := "{}\n" + `{"mes":"hi","extra":{"dshgo":{"tavernState":{` + raw + `}}}}`
		room, err := l.New(card, "", history)
		if err != nil {
			t.Fatal(err)
		}
		s := stateRead(t, l, card, room.ID)
		if s.Legacy || s.Writable || len(s.Issues) == 0 {
			t.Fatal(s)
		}
		if _, err = l.SetStateValue(card, room.ID, s.Revision, "/count", "2"); !errors.Is(err, errStateProtected) {
			t.Fatal(err)
		}
		data, err := l.Export(card, room.ID)
		if err != nil || string(data) != history || strings.Contains(string(data), "count") {
			t.Fatal("protected state changed")
		}
	}
}

func TestStateExactEditorValues(t *testing.T) {
	const cardJSON = `{"name":"Clock","first_mes":"tick","extensions":{"dshgo":{"state":{
		"schema":{"type":"object","properties":{"clock":{"type":"integer","default":9007199254740993}}}}}}}`
	l, card, id := directorLibrary(t, cardJSON, "{}\n"+`{"mes":"old"}`)
	before := stateRead(t, l, card, id)
	if !before.InitialValuesAvailable || before.ValueJSON != `{"clock":9007199254740993}` {
		t.Fatal("preview changed the integer", before.ValueJSON)
	}
	got, err := l.SetStateValue(card, id, before.Revision, "/clock", "9007199254740995")
	if err != nil || !got.Applied || got.Snapshot.ValueJSON != `{"clock":9007199254740995}` {
		t.Fatal("readback changed the integer", got.Snapshot.ValueJSON, err)
	}
}
