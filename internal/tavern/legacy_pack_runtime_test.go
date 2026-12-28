package tavern

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"
)

func TestLegacyPackRuntimeMapping(t *testing.T) {
	m := migration{
		packIDs:          map[string]string{"old": "local", "same": "same"},
		migratedBindings: map[string]string{"adopted": "old", "unchanged": "same", "mismatch": "same", "unavailable": "absent"},
	}
	raw := json.RawMessage(`{"v":1,"future":true,"bindings":{
		"adopted":{"installedPackId":"old","onceEpoch":2,"worldInfo":{"entries":{}},"rules":["r"],"events":{"once":["e"]},"unknown":9007199254740993},
		"mismatch":{"installedPackId":"old"},"orphan":{"installedPackId":"old"},
		"unavailable":{"installedPackId":"absent"},"unchanged":{"installedPackId":"same"},
		"bad":{"installedPackId":null},"extra":null}}`)
	got := m.remapPackCarrier(raw)
	want := storyJSON(raw).(storyObject)
	rows := want["bindings"].(storyObject)
	rows["adopted"].(storyObject)["installedPackId"] = "local"
	rows["orphan"].(storyObject)["installedPackId"] = legacyID("detached-pack", "old")
	rows["mismatch"].(storyObject)["installedPackId"] = legacyID("detached-pack", "old")
	rows["unavailable"].(storyObject)["installedPackId"] = legacyID("detached-pack", "absent")
	if !stateEqual(storyJSON(got), want) || !bytes.Contains(got, []byte("9007199254740993")) {
		t.Fatal("changed data outside the mapped installation ids")
	}
	for _, text := range []string{"null", `{"v":1,"bindings":null}`,
		`{"v":2,"bindings":{"adopted":{"installedPackId":"old"}}}`,
		`{"v":1,"bindings":{"unchanged":{"installedPackId":"same"}}}`} {
		if m.remapPackCarrier([]byte(text)) != nil {
			t.Fatal("rewrote a foreign or unchanged carrier")
		}
	}
}

func TestLegacyPackRuntimeCollision(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	saved, err := l.ImportPack(t.Context(), libraryPack(t, "sea", "1", "map"))
	if err != nil {
		t.Fatal(err)
	}
	local := saved.Version.Ref.InstalledPackID
	const state = `{"dshgoPackRuntime":{"v":1,"bindings":{"linked":{"installedPackId":"old","onceEpoch":1,
		"worldInfo":{"entries":{"world":{"entry":{"matches":9}}}}}}}}`
	source := legacyPackFixture(t, "old")
	fixtureSQL(t, source, packBindingSchema+fmt.Sprintf(`
		INSERT INTO gameplay_scopes VALUES('global','',1);
		INSERT INTO gameplay_bindings VALUES('linked','global','',1,'old','1',1,0,0,1,'{}','{}');
		INSERT INTO gameplay_source_ids VALUES('linked','castCard','bell','','one',NULL,NULL),
			('linked','opaque','cover','','two',NULL,NULL);
		UPDATE chats SET metadata='%[1]s';
		INSERT INTO node_states(node_id,full_json) VALUES ('root','%[1]s');
		INSERT INTO node_states(node_id,delta_json) VALUES ('a','[]'), ('a1','[]'), ('b','[]'), ('b1','[]');`, state))
	migrate := func(adopted int) {
		t.Helper()
		p, err := l.Preview(t.Context(), source)
		if err != nil || p.Chats != 1 || p.Bindings != adopted || p.SkippedBindings != 1-adopted {
			t.Fatal("migration counts", p.Chats, p.Bindings, p.SkippedBindings, err)
		}
		if err := l.Confirm(t.Context(), p.ID); err != nil {
			t.Fatal(err)
		}
	}
	card := legacyID("card", "card")
	check := func(chat, installed string) []byte {
		t.Helper()
		path, err := l.path(card, legacyID("chat", chat))
		if err != nil {
			t.Fatal(err)
		}
		history, err := readTree(path)
		if err != nil {
			t.Fatal(err)
		}
		for i, n := range history {
			raw := history.storyState(i)[packRuntimeKey]
			if !bytes.Contains(raw, encoded(installed)) ||
				!bytes.Contains(raw, []byte(`"matches":9`)) || i > 0 && n.macroState()[packRuntimeKey] == nil {
				t.Fatal("wrong snapshot identity", chat, i)
			}
		}
		return encoded(history)
	}
	migrate(1)
	check("story", local)
	if _, err := l.Change(card, legacyID("chat", "story"), 1, "edit", "local edit"); err != nil {
		t.Fatal(err)
	}
	before := check("story", local)
	// Reimport skips the already-owned scope. Even an exact binding match
	// cannot lend the new chat an active runtime from the first import.
	fixtureSQL(t, source, fmt.Sprintf(`
		INSERT INTO chats(id,character_id,title,created_at,updated_at,metadata,settings)
			VALUES ('other','card','Other',2,3,'%[1]s','{}');
		INSERT INTO nodes(id,chat_id,parent_id,depth,role,speaker,text,at,extra)
			VALUES ('other-root','other',NULL,1,'user','Guest','question',2,'{"dshgo":{"tavernState":%[1]s}}');
		UPDATE chats SET selected_root_id='other-root',current_leaf_id='other-root' WHERE id='other';`, state))
	migrate(0)
	if !bytes.Equal(before, check("story", local)) {
		t.Fatal("reimport overwrote a local branch")
	}
	check("other", legacyID("detached-pack", "old"))
}
