package tavern

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

const archiveChapter = `{"acts":[{"id":"dock","title":"Archive"}],"private-annotation":"ignored"}`

func archivedStory(t *testing.T, l *Library, card, id string) (tree, string, string) {
	t.Helper()
	path, err := l.path(card, id)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	s := packStorySnapshot{Sources: sha256.Sum256([]byte("legacy config")), Story: []byte(archiveChapter)}
	ref := hex.EncodeToString(s.Sources[:])
	doc[0].LegacyStories = map[string]legacyPackStory{ref: {Snapshot: s, Check: s.configID()}}
	d := parsePackStory(s.Story)
	progress := d.settle(nil, false, nil, "old")["runtime"]
	leaf := doc.leaf()
	doc[leaf].Row["extra"] = encoded(storyObject{"dshgo": storyObject{
		"storyIssues":  []any{storyObject{"path": "private-condition"}},
		"storyEffects": []any{storyObject{"cause": "private-receipt"}},
	}})
	if err := doc[leaf].putMacroState(fields{packConfigKey: encoded(ref), storyKey: encoded(progress), "variables": encoded(storyObject{"local": 7})}); err != nil {
		t.Fatal(err)
	}
	if err := save(path+".tree", encoded(doc)); err != nil {
		t.Fatal(err)
	}
	return doc, path, ref
}

func TestLegacyPackStoryProjection(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, "")
	doc, path, ref := archivedStory(t, l, card, id)
	view, err := l.Director(card, id)
	if err != nil || view.Story["historical"] != true || view.Story["currentActId"] != "dock" || bytes.Contains(encoded(view.Story), []byte("private-")) {
		t.Fatal("unsafe archive projection", err)
	}
	portable, err := l.Export(card, id)
	if err != nil || bytes.Contains(portable, []byte("private-annotation")) || !bytes.Contains(portable, []byte(ref)) {
		t.Fatal("unexpected archive data", err)
	}
	unbound, err := parseTree(portable)
	if err != nil || unbound.storyPanel(fields{}, false)["unresolved"] != true {
		t.Fatal("unbound archive projected a chapter", err)
	}
	for _, change := range []func(*legacyPackStory){
		func(a *legacyPackStory) { a.Snapshot.Story = encoded(storyObject{"outline": "changed"}) },
		func(a *legacyPackStory) { a.Snapshot.Sources[0]++; a.Check = a.Snapshot.configID() },
	} {
		altered := doc[0].LegacyStories[ref]
		change(&altered)
		current, err := readTree(path)
		if err != nil {
			t.Fatal(err)
		}
		current[0].LegacyStories[ref] = altered
		if current.acceptsPackStory(current.leaf()) || current.storyPanel(fields{}, false)["unresolved"] != true {
			t.Fatal("unverified snapshot accepted")
		}
	}
	if err := doc[doc.leaf()].putMacroState(fields{storyKey: encoded(storyObject{})}); err != nil {
		t.Fatal(err)
	}
	if doc.acceptsPackStory(doc.leaf()) {
		t.Fatal("corrupt branch runtime accepted")
	}
}

func TestLegacyPackStoryResume(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, "")
	_, _, ref := archivedStory(t, l, card, id)
	scope := PackTarget{Kind: "character", CardID: card}
	binding := addBound(t, l, scope, turnStoryPack(t, l, "voyage", "one", `{"story":{"acts":[{"id":"sea"}]}}`))
	if _, err := l.SetDirector(card, id, true, 1000); err != nil {
		t.Fatal(err)
	}
	send := func(finish string) DirectorState {
		t.Helper()
		if _, err := l.Generate(t.Context(), card, id, "sail", storyModel(t, finish), Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
		return directorIdle(t, l, card, id)
	}
	if v := send("stop"); v.Story["historical"] != true || !stateEqual(v.Story["actTurns"], 1) {
		t.Fatal("different story replaced the archive")
	}
	editBound(t, l, scope, PackEdit{Kind: "remove", BindingID: binding})
	addBound(t, l, scope, turnStoryPack(t, l, "voyage", "two", `{"story":`+archiveChapter+`}`))
	if _, err := l.SetDirector(card, id, false, 1000); err != nil {
		t.Fatal(err)
	}
	if v := send("stop"); v.Story["historical"] != true {
		t.Fatal("disabled director replaced the archive")
	}
	if _, err := l.SetDirector(card, id, true, 1000); err != nil {
		t.Fatal(err)
	}
	if v := send("length"); v.Story["historical"] != true {
		t.Fatal("partial turn adopted a definition")
	}
	if v := send("stop"); v.Story["historical"] == true || !stateEqual(v.Story["actTurns"], 2) {
		t.Fatal("matching chapter failed to resume")
	}
	state, n := storyBranch(t, l, card, id)
	if n != 1 || storyJSON(state[packConfigKey]) == ref {
		t.Fatal("new branch did not adopt local identity")
	}
}
