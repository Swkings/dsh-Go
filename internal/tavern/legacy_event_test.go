package tavern

import "testing"

func TestLegacyCardEventBranches(t *testing.T) {
	source := legacyGroupFixture(t)
	const ledger = `{"version":1,"consumed":[{"eventId":"run:event:0","handlerId":"dock"}],"pendingPrompts":[{"id":"p","text":"next"}]}`
	fixtureSQL(t, source, `
		UPDATE group_chats SET initial_state='{"dshgoDirectorEventRuntime":{"version":1}}' WHERE chat_id='group';
		INSERT INTO node_states(node_id,full_json) VALUES ('host','{"dshgoDirectorEventRuntime":null}');
		INSERT INTO node_states(node_id,delta_json) VALUES
		  ('user','[{"op":"replace","path":"/dshgoDirectorEventRuntime","value":`+ledger+`}]'),
		  ('left','[{"op":"remove","path":"/dshgoDirectorEventRuntime"}]'), ('right','[]');`)
	l, card, id, nodes := migrateStory(t, source, "group")
	defer l.Close()
	for i, want := range []string{`{"version":1}`, "null", ledger, "", ledger} {
		if got := string(nodes.storyState(i)[eventKey]); got != want {
			t.Fatalf("node %d: %s", i, got)
		}
	}
	if _, err := l.DeleteMessage(card, id, 2); err != nil {
		t.Fatal(err)
	}
	raw, err := l.Export(card, id)
	if err != nil {
		t.Fatal(err)
	}
	copy, err := l.New(card, "", string(raw))
	if err != nil {
		t.Fatal(err)
	}
	path, err := l.path(card, copy.ID)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := restored.storyState(restored.leaf())[eventKey]; !stateEqual(storyJSON(got), storyJSON([]byte(ledger))) {
		t.Fatalf("event checkpoint lost on export: %s", got)
	}
}
