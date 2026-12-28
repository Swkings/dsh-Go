package tavern

import (
	"bytes"
	"testing"
)

func TestPackStorySnapshotBoundary(t *testing.T) {
	l, host, chat := directorLibrary(t, directorCardJSON, "")
	target := PackTarget{Kind: "character", CardID: host}
	v := directorEveryPack(t, l, "island", `{"story":{"acts":[{"id":"dock","title":"Private chapter"}],"author":"unpublished-note"}}`)
	binding := addBound(t, l, target, v)
	path, _ := l.path(host, chat)
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	card, _, err := l.directorCard(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := l.currentPackStory(path, doc, card)
	if err != nil || cfg == nil || cfg.story == nil || cfg.id == "" || cfg.protected || cfg.fallback {
		t.Fatal("missing composition", err)
	}
	leaf := doc.leaf()
	if leaf == 0 {
		t.Fatal("missing greeting")
	}
	saved := fields{"messageVariables": encoded(storyObject{"local": 7})}
	cfg.adopt(doc, saved)
	if err := doc[leaf].putMacroState(saved); err != nil {
		t.Fatal(err)
	}
	if err := save(path+".tree", encoded(doc)); err != nil {
		t.Fatal(err)
	}
	editBound(t, l, target, PackEdit{Kind: "remove", BindingID: binding})
	loaded, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	history, ok := loaded.savedPackStory(leaf)
	if !ok || history == nil || history.id != cfg.id || !loaded.acceptsPackStory(leaf) || history.story.fingerprint != cfg.story.fingerprint {
		t.Fatal("historical story was not recoverable")
	}
	exported, err := l.Export(host, chat)
	if err != nil || !bytes.Contains(exported, []byte(cfg.id)) || bytes.Contains(exported, []byte("unpublished-note")) || bytes.Contains(exported, []byte("PackStories")) {
		t.Fatal("invalid portable reference", err)
	}
	foreign, err := parseTree(exported)
	if err != nil || foreign.acceptsPackStory(foreign.leaf()) {
		t.Fatal("foreign definition was trusted", err)
	}
	for _, item := range []fields{
		{"messageVariables": encoded(storyObject{"dshgo": nil})},
		{"dshgoStateRuntime": encoded(storyObject{})},
		{eventKey: encoded(storyObject{})},
		{"dshgoSecretRuntime": encoded(storyObject{})},
		{packConfigKey: encoded("foreign")},
	} {
		check, err := readTree(path)
		if err != nil || check[leaf].putMacroState(item) != nil || check.acceptsPackStory(leaf) {
			t.Fatal("accepted incompatible history", err)
		}
	}
	changed := loaded[0].PackStories[cfg.id]
	changed.Story = encoded(storyObject{"outline": "new"})
	loaded[0].PackStories[cfg.id] = changed
	if _, ok := loaded.savedPackStory(leaf); ok {
		t.Fatal("altered snapshot was accepted")
	}
}

func TestPackStorySelection(t *testing.T) {
	l, host, chat := directorLibrary(t, directorCardJSON, "")
	path, _ := l.path(host, chat)
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	card, _, err := l.directorCard(path)
	if err != nil {
		t.Fatal(err)
	}
	get := func() *packStoryConfig {
		t.Helper()
		cfg, err := l.currentPackStory(path, doc, card)
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	global := PackTarget{Kind: "global"}
	room := PackTarget{Kind: "chat", CardID: host, ChatID: chat}
	addBound(t, l, global, directorEveryPack(t, l, "global", `{"story":{"acts":[{"id":"global"}]}}`))
	addBound(t, l, PackTarget{Kind: "character", CardID: host}, directorEveryPack(t, l, "host", `{"story":{"acts":[{"id":"host"}]}}`))
	if cfg := get(); cfg == nil || cfg.story == nil || cfg.story.acts[0].id != "host" {
		t.Fatal("host did not replace global")
	}
	addBound(t, l, room, directorEveryPack(t, l, "chat", `{"story":null}`))
	if cfg := get(); cfg == nil || cfg.story != nil || cfg.fallback {
		t.Fatal("explicit null fell back to earlier story")
	}
	addBound(t, l, global, directorEveryPack(t, l, "protected", `{"director":{"secretSlots":{}}}`))
	addBound(t, l, room, directorEveryPack(t, l, "reset", `{"director":{"secretSlots":null}}`))
	if cfg := get(); cfg == nil || !cfg.protected || cfg.story != nil {
		t.Fatal("later pack removed protection")
	}
}
