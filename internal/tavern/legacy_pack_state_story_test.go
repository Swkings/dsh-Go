package tavern

import (
	"bytes"
	"fmt"
	"testing"
)

// As in the Dart fixture, the complete configuration is hashed after the
// mutation. Even a consistent digest cannot replace the original owner.
func legacyStoryStateFixture(t *testing.T, change string) (string, string) {
	t.Helper()
	p, err := decodePack(legacyStateArchive(t, "one"))
	if err != nil {
		t.Fatal(err)
	}
	story := storyFixture(t, `{"outline":"private-definition","acts":[{"id":"dock","when":{"==":[{"var":"n"},8]}},{"id":"sea"}]}`)
	own := storyObject{"story": story}
	p.manifest["dshgo"] = own
	if change == "secret" {
		own["director"] = storyObject{"secretSlots": []any{}}
	}
	if change == "hidden" {
		packRows(p.manifest["schemaPatches"])[0]["node"].(storyObject)["x-dsh-hidden"] = true
	}
	raw, err := encodePack(p.manifest, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir, id := legacyStateFixture(t, raw, func(x storyObject) {
		source := packRows(x["sources"])[1]
		source["raw"], source["rawPresent"] = own, true
		owner := packRows(x["fieldSources"])[0]["winner"]
		fact := legacyConfigFacts(x)["/story"]
		fact["present"], fact["executable"], fact["source"] = true, true, owner
		x["effective"].(storyObject)["story"] = story
		field := storyObject{"path": "/story", "sourcePath": "/story", "winner": owner, "shadowed": []any{}}
		x["fieldSources"] = append(x["fieldSources"].([]any), field)
		host := storyObject{"kind": "card", "characterId": "card"}
		switch change {
		case "owner":
			fact["source"], field["winner"] = host, host
		case "shadowed":
			field["shadowed"] = []any{host}
		case "effective":
			x["effective"].(storyObject)["story"] = storyObject{"acts": []any{}}
		case "unavailable":
			fact["executable"] = false
		}
	})
	progress := parseStory(story, 1).initial()
	progress["actTurns"], progress["lastInvocationId"] = int64(2), "archived"
	if change == "fingerprint" {
		progress["definitionFingerprint"] = "other"
	}
	fixtureSQL(t, dir, fmt.Sprintf(`
		UPDATE node_states SET full_json=json_set(full_json,'$.dshgoStoryRuntime',json('%s')) WHERE node_id='root';
		UPDATE nodes SET extra=json_set(extra,'$.dshgo.storyIssues',json('[{"code":"private-story-audit"}]')) WHERE id='b1';`, encoded(progress)))
	return dir, id
}

func TestLegacyPackStateStoryResume(t *testing.T) {
	dir, id := legacyStoryStateFixture(t, "")
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	p, err := l.Preview(t.Context(), dir)
	if err != nil || p.EnabledBindings != 1 {
		t.Fatal("no eligible binding", err)
	}
	if err := l.Confirm(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	card, chat := legacyID("card", "card"), legacyID("chat", "story")
	check := func(enabled bool) StateSnapshot {
		t.Helper()
		s := stateRead(t, l, card, chat)
		view, err := l.Director(card, chat)
		if err != nil || view.Enabled || view.PackPromptsEnabled || view.PackStateEventsEnabled || !stateEqual(s.Values, storyObject{"n": 7}) ||
			s.Writable != enabled || view.Story["historical"] != true || view.Story["currentActId"] != "dock" || !stateEqual(view.Story["actTurns"], 2) ||
			bytes.Contains(encoded(view.Story), []byte("private-")) {
			t.Fatal("wrong historical state or activation", err)
		}
		return s
	}
	check(false)
	target := PackTarget{Kind: "character", CardID: card}
	toggle := func(on bool) {
		t.Helper()
		editBound(t, l, target, PackEdit{Kind: "setEnabled", BindingID: "b", Enabled: &on})
	}
	toggle(true)
	check(true)
	toggle(false)
	check(false)
	toggle(true)
	v := check(true)
	edit, err := l.SetStateValue(card, chat, v.Revision, "/n", "8")
	if err != nil || !edit.Applied {
		t.Fatal("local state edit", err)
	}
	updated, err := l.Director(card, chat)
	if err != nil || updated.Story["currentActId"] != "dock" || updated.Story["historical"] != true || bytes.Contains(encoded(updated.Story), []byte("private-")) {
		t.Fatal("manual adoption exposed an old audit or advanced story", err)
	}
	before, _ := storyBranch(t, l, card, chat)
	if storyJSON(before[packConfigKey]) == id {
		t.Fatal("edit did not adopt the local state")
	}
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	advanced := eventStep(t, l, card, chat, "stop", false)
	if advanced.Story["currentActId"] != "sea" || advanced.Story["historical"] == true || len(advanced.Story["effects"].([]any)) != 1 {
		t.Fatal("local chapter did not replace the archive")
	}
	out, err := l.Export(card, chat)
	if err != nil || bytes.Contains(out, []byte("private-definition")) || !bytes.Contains(out, []byte("private-story-audit")) {
		t.Fatal("configuration leaked or original audit lost", err)
	}
}

func TestLegacyPackStateStoryMismatch(t *testing.T) {
	for _, change := range []string{"owner", "shadowed", "effective", "unavailable", "fingerprint", "secret", "hidden"} {
		t.Run(change, func(t *testing.T) {
			dir, _ := legacyStoryStateFixture(t, change)
			l := &Library{dir: t.TempDir()}
			t.Cleanup(l.Close)
			p, err := l.Preview(t.Context(), dir)
			if err != nil {
				t.Fatal(err)
			}
			if err = l.ConfirmMigration(t.Context(), p.ID, true); err != nil {
				t.Fatal(err)
			}
			card, chat := legacyID("card", "card"), legacyID("chat", "story")
			s := stateRead(t, l, card, chat)
			view, err := l.Director(card, chat)
			if err != nil || s.Writable || s.ValueExists || view.Story["valid"] == true || view.PackStateEventsAvailable {
				t.Fatal("unverified story and state trusted", err)
			}
		})
	}
}
