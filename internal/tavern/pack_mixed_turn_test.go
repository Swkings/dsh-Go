package tavern

import (
	"bytes"
	"fmt"
	"testing"
)

func TestPackMixedStateAndStory(t *testing.T) {
	const schema = `{"type":"object","properties":{"day":{"type":"integer","default":1}}}`
	const roots = `,"schemaPatches":[{"path":"","node":` + schema + `}]`
	const state = `"state":{"schema":` + schema + `,"rules":[{"id":"dawn","when":true,
		"do":[{"type":"state","ops":[{"op":"add","path":"/day","value":1,"why":"dawn"}]}]}]}`
	const story = `"story":{"outline":"private-outline","acts":[
		{"id":"sea","goal":"private goal","when":{"==":[{"var":"day"},2]}},
		{"id":"port","when":{"==":[{"var":"day"},5]}},{"id":"home"}]}`
	for _, tc := range []struct{ name, card, pack, patches string }{
		{"host-state", state, story, ""},
		{"host-story", story, state, roots},
		{"same-pack", "", state + "," + story, roots},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := &Library{dir: t.TempDir()}
			t.Cleanup(l.Close)
			card, err := l.Import([]byte(`{"name":"Ada","first_mes":"At anchor","extensions":{"dshgo":{` + tc.card + `}}}`))
			if err != nil {
				t.Fatal(err)
			}
			manifest := fmt.Sprintf(`{"formatVersion":1,"packId":"voyage","packVersion":"1","dshgo":{%s}%s}`, tc.pack, tc.patches)
			pack, err := l.ImportPack(t.Context(), packCodecZIP(t, packCodecFile{packRoot, manifest}))
			if err != nil {
				t.Fatal(err)
			}
			addBound(t, l, PackTarget{Kind: "character", CardID: card.ID}, pack.Version)
			chat, err := l.New(card.ID, "Sailor", "")
			if err != nil {
				t.Fatal(err)
			}
			id := chat.ID
			initial, err := l.SetDirector(card.ID, id, true, 1000)
			if err != nil || initial.Story["currentActId"] != "sea" || initial.Story["initialized"] != false {
				t.Fatal("greeting must explain the effective story without running it", err)
			}
			start, _ := storyBranch(t, l, card.ID, id)
			if start[packConfigKey] == nil || start[storyKey] != nil {
				t.Fatal("greeting did not adopt just the initial state")
			}
			check := func(day int, act string, automatic bool) StateSnapshot {
				t.Helper()
				v := stateRead(t, l, card.ID, id)
				values, _ := v.Values.(storyObject)
				if !v.Writable || !v.CanAutomate || v.AutomaticEnabled != automatic || !stateEqual(values["day"], day) {
					t.Fatalf("expected writable day %d, automatic=%v", day, automatic)
				}
				view := directorIdle(t, l, card.ID, id)
				if !view.Enabled || view.Story["nodeId"] != v.NodeID || view.Story["valid"] != true || view.Story["currentActId"] != act {
					t.Fatalf("expected act %s on state node %d", act, v.NodeID)
				}
				saved, _ := storyBranch(t, l, card.ID, id)
				if !bytes.Equal(saved[packConfigKey], start[packConfigKey]) {
					t.Fatal("state and story switched configuration within an unchanged binding")
				}
				return v
			}
			model := storyModel(t, "stop")
			send := func() {
				t.Helper()
				if _, err := l.Generate(t.Context(), card.ID, id, "next", model, Channel{}, func(string) {}); err != nil {
					t.Fatal(err)
				}
			}
			check(1, "sea", true)
			send()
			v := check(2, "port", true)
			before, _ := storyBranch(t, l, card.ID, id)
			off, err := l.SetStateEnabled(card.ID, id, v.Revision, false)
			if err != nil {
				t.Fatal(err)
			}
			// A manual edit still runs state rules. Only a completed reply
			// may apply the chapter condition to the resulting saved value.
			edit, err := l.SetStateValue(card.ID, id, off.Revision, "/day", "4")
			if err != nil || !edit.Applied {
				t.Fatal("manual edit rejected after a chapter transition", err)
			}
			check(5, "port", false)
			after, _ := storyBranch(t, l, card.ID, id)
			if !bytes.Equal(before[storyKey], after[storyKey]) {
				t.Fatal("editing a value advanced story progress")
			}
			send()
			check(5, "home", false)

			data, err := l.Export(card.ID, id)
			if err != nil || bytes.Contains(data, []byte("private-outline")) || bytes.Contains(data, []byte("private goal")) {
				t.Fatal("portable chat exposed its definition", err)
			}
			copy, err := l.New(card.ID, "", string(data))
			if err != nil {
				t.Fatal(err)
			}
			history, err := l.Director(card.ID, copy.ID)
			if err != nil || history.Story["unresolved"] != true || stateRead(t, l, card.ID, copy.ID).Writable {
				t.Fatal("the same live binding cannot authenticate an imported reference", err)
			}
			path, _ := l.path(card.ID, id)
			doc, err := readTree(path)
			if err != nil || len(doc[0].PackStates) != 1 || len(doc[0].PackStories) != 0 {
				t.Fatal("expected one private snapshot for both definitions", err)
			}
			ref := storyJSON(start[packConfigKey]).(string)
			snapshot := doc[0].PackStates[ref]
			snapshot.Story = encoded(storyObject{"outline": "replacement"})
			doc[0].PackStates[ref] = snapshot
			if _, ok := doc.savedPackStory(doc.leaf()); ok {
				t.Fatal("edited story was trusted")
			}
			if _, ok := doc.savedPackState(doc.leaf()); ok {
				t.Fatal("edited story left the state definition trusted")
			}
		})
	}
}
