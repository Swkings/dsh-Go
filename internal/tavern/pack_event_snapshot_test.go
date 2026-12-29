package tavern

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestPackEventSnapshotBranches(t *testing.T) {
	packs := stateConfigPacks("a", "b", "other")
	sources := []packDefinitionSource{
		eventPackSource(t, "a"), eventPackSource(t, "b"),
		{"other", storyFixture(t, `{"resources":[{"path":"unrelated-media"}]}`)},
	}
	sources[0].manifest["name"] = "unrelated-pack"
	original := composePackEvents(nil, packs, sources)
	s := original.snapshot(packs, sources)
	id := s.configID()
	if !strings.HasPrefix(id, "go-event-v1-") || len(s.Bindings) != 2 || bytes.Contains(encoded(s), []byte("unrelated-")) {
		t.Fatal("missing or overly broad declaration")
	}
	doc := tree{{Row: fields{}}}
	if c, ok := doc.savedPackEvents(0); !ok || c != nil {
		t.Fatal("fresh branch")
	}
	adopt := func(s packEventSnapshot) int {
		t.Helper()
		leaf := doc.append(0, messageRow("A", "reply", false))
		// A malformed event ledger on b excludes its handlers from the
		// current capability, not from the recoverable definition.
		saved := fields{packRuntimeKey: []byte(`{"v":1,"bindings":{"b":{"installedPackId":"installed","onceEpoch":2,"events":false}}}`)}
		s.adopt(doc, saved)
		if len(saved) != 2 || doc[leaf].putMacroState(saved) != nil {
			t.Fatal("event adoption")
		}
		return leaf
	}
	one := adopt(s)
	packs[0].Bindings[0].PackRef.PackVersion = "v2"
	changed := original.snapshot(packs, sources)
	if changed.configID() == id {
		t.Fatal("version replacement did not change the configuration")
	}
	sources[0] = packDefinitionSource{"a", storyFixture(t, `{"dshgo":`+strings.Replace(localPackEvents, "private-notice", "new-notice", 1)+`}`)}
	current := composePackEvents(nil, packs, sources)
	next := current.snapshot(packs, sources)
	current.checkBranch(doc, one, false)
	if next.configID() == changed.configID() || len(current.handlers) != 2 || current.handlers[0].wireName != original.handlers[0].wireName {
		t.Fatal("compatible change reset the source or admitted a broken ledger")
	}
	two := adopt(next)
	child := doc.append(one, messageRow("B", "child", true))
	for leaf, text := range map[int]string{one: "private-notice", child: "private-notice", two: "new-notice"} {
		c, ok := doc.savedPackEvents(leaf)
		if !ok || c == nil || len(c.handlers) != 4 || c.handlers[0].actions[0].(storyObject)["text"] != text ||
			c.handlers[2].wireName != original.handlers[2].wireName {
			t.Fatal("history depended on live bindings or another branch")
		}
	}
	if len(doc[0].PackEvents) != 2 || doc.acceptsPackStory(one) {
		t.Fatal("shared consumption and story domains")
	}
	altered := s
	altered.Sources[0]++
	doc[0].PackEvents[id] = altered
	if _, ok := doc.savedPackEvents(one); ok {
		t.Fatal("trusted an altered snapshot")
	}
	current.checkBranch(doc, child, false)
	if len(current.handlers) != 0 || !doc.onlyPackEvents(two) {
		t.Fatal("corrupt history did not stay isolated")
	}
	for _, bad := range []packEventDeclaration{
		s.Bindings[0],
		{BindingID: "b", InstalledPackID: "installed"},
		{BindingID: "b", InstalledPackID: "installed", EventRules: []byte(`{"v":2,"rules":[]}`)},
	} {
		invalid := packEventSnapshot{Sources: s.Sources, Bindings: []packEventDeclaration{s.Bindings[0], bad}}
		if _, ok := doc.savedPackEvents(adopt(invalid)); ok {
			t.Fatal("accepted an invalid registry with a matching hash")
		}
	}
}

func TestPackEventSnapshotPanels(t *testing.T) {
	l, host, chat := directorLibrary(t, directorCardJSON, "")
	target := PackTarget{Kind: "character", CardID: host}
	key := addBound(t, l, target, turnStoryPack(t, l, "island", "one", localPackEvents))
	path, _ := l.path(host, chat)
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	packs, sources, err := l.packDefinitions(path)
	if err != nil {
		t.Fatal(err)
	}
	c := composePackEvents(nil, packs, sources)
	s := c.snapshot(packs, sources)
	runtime := storyObject{"v": 1, "bindings": storyObject{key: storyObject{
		"installedPackId": c.handlers[0].source.installedPackID, "onceEpoch": c.handlers[0].source.onceEpoch,
		"events": storyObject{"once": []string{"private-first"}}, "worldInfo": storyObject{"entries": storyObject{}},
	}}}
	saved := fields{packRuntimeKey: encoded(runtime)}
	s.adopt(doc, saved)
	leaf := doc.leaf()
	if doc[leaf].putMacroState(saved) != nil || save(path+".tree", encoded(doc)) != nil {
		t.Fatal("failed to persist event snapshot")
	}
	editBound(t, l, target, PackEdit{Kind: "remove", BindingID: key})
	panel, err := l.Director(host, chat)
	if err != nil || panel.Story != nil {
		t.Fatal("valid event history misreported as a missing story", err)
	}
	v := stateRead(t, l, host, chat)
	if !v.Legacy || !v.Writable || v.CanAutomate {
		t.Fatal("ordinary variables became unavailable or acquired state automation")
	}
	edit, err := l.SetStateValue(host, chat, v.Revision, "/local", "3")
	if err != nil || !edit.Applied {
		t.Fatal("ordinary variable edit", err)
	}
	loaded, err := readTree(path)
	if err != nil || !loaded.onlyPackEvents(leaf) || !bytes.Equal(loaded.storyState(leaf)[packRuntimeKey], saved[packRuntimeKey]) {
		t.Fatal("editing variables changed pack ledgers", err)
	}
	if vars, err := loaded.scriptVariables(); err != nil || !stateEqual(vars, storyObject{"local": 3}) {
		t.Fatal("wrong script variable domain", err)
	}
	raw, err := l.Export(host, chat)
	if err != nil || !bytes.Contains(raw, []byte(s.configID())) || bytes.Contains(raw, []byte("private-key")) ||
		bytes.Contains(raw, []byte("private-notice")) || bytes.Contains(raw, []byte("PackEvents")) {
		t.Fatal("private registry leaked or event reference missing", err)
	}
	portable, err := parseTree(raw)
	if err != nil || portable.onlyPackEvents(portable.leaf()) {
		t.Fatal("trusted a portable reference", err)
	}
	baseline := encoded(loaded)
	for _, extra := range []fields{
		{packConfigKey: encoded("foreign")}, {storyKey: encoded(nil)}, {eventKey: encoded(nil)},
		{"messageVariables": encoded(storyObject{"dshgo": nil})}, {"dshgoStateRuntime": encoded(nil)},
		{"dshgoSecretRuntime": encoded(storyObject{})}, {packRuntimeKey: encoded(nil)},
	} {
		var branch tree
		if json.Unmarshal(baseline, &branch) != nil || branch[leaf].putMacroState(extra) != nil || save(path+".tree", encoded(branch)) != nil {
			t.Fatal("failed to store incompatible checkpoint")
		}
		current := composePackEvents(nil, packs, sources)
		current.checkBranch(branch, leaf, false)
		if len(current.handlers) > 0 || branch.onlyPackEvents(leaf) || stateRead(t, l, host, chat).Writable {
			t.Fatal("event history bypassed protection")
		}
	}
}

func TestPackEventStorySplitSnapshot(t *testing.T) {
	// The previous writer used one row for the registry and one for the chapter.
	const id = "go-event-v1-f646c42ffedc85be5408db3b53b46d7fe5c6756efac2c3fb4bbd511bab9f72c6"
	const raw = `{"Sources":[37,203,236,193,148,142,181,29,67,154,23,144,211,119,197,162,62,157,233,240,35,201,254,53,44,209,63,147,78,248,235,215],
  "Bindings":[
    {"InstalledPackID":"installed","BindingID":"a","OnceEpoch":1,"EventRules":{"rules":[{"do":[{"text":"hello","type":"notice"}],"id":"ring","name":"bell","when":true}],"v":1}},
    {"InstalledPackID":"installed","BindingID":"b","OnceEpoch":2,"Story":{"acts":[{"id":"dock"}]}}
  ]}`
	var s packEventSnapshot
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatal(err)
	}
	doc := tree{{Row: fields{"chat_metadata": encoded(fields{packConfigKey: encoded(id)})}, PackEvents: map[string]packEventSnapshot{id: s}}}
	c, ok := doc.savedPackEvents(0)
	if !ok || c == nil || !c.storyFromPack || c.story == nil || len(c.handlers) != 1 || c.handlers[0].source.bindingID != "a" {
		t.Fatal("lost a split story and event snapshot")
	}
}
