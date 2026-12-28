package tavern

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"
)

func TestLegacyRootedGroupState(t *testing.T) {
	source := legacyGroupFixture(t)
	fixtureFile(t, filepath.Join(source, "characters", "card", "card.json"), []byte(stateTurnCard))
	fixtureSQL(t, source, `
		UPDATE group_chats SET initial_state='{"dshgoPackDefinitionConfigId":"historical","messageVariables":{"dshgo":{"day":2}},"dshgoStateRuntime":{"version":1},"dshgoStoryRuntime":{"version":1}}' WHERE chat_id='group';
		UPDATE chats SET metadata='{"dshgoStoryRuntime":null,"vendor":"preserved"}' WHERE id='group';
		INSERT INTO node_states(node_id,full_json) VALUES ('right','{"messageVariables":{"dshgo":{"day":8}}}');`)
	l, card, id, nodes := migrateStory(t, source, "group")
	initial := nodes.storyState(0)
	if string(initial["dshgoPackDefinitionConfigId"]) != `"historical"` || string(initial["dshgoStoryRuntime"]) != "null" ||
		string(initial["messageVariables"]) != `{"dshgo":{"day":2}}` || string(initial["dshgoStateRuntime"]) != `{"version":1}` {
		t.Fatal("lost initial gameplay state or overwrote explicit null")
	}
	if v := stateRead(t, l, card, id); !v.Writable || !stateEqual(v.Values, storyObject{"day": 8}) {
		t.Fatal("initial state shadowed a complete node")
	}
	if _, err := l.DeleteFrom(card, id, 1); err != nil {
		t.Fatal(err)
	}
	run, err := l.beginModelTurn(card, id)
	if err != nil {
		t.Fatal(err)
	}
	p, err := run.prepareState("normal")
	run.end()
	if err != nil || p != nil {
		t.Fatal("root offered state without historical configuration", err)
	}
	if _, err := l.SendOnly(card, id, "again"); err != nil {
		t.Fatal(err)
	}
	v := stateRead(t, l, card, id)
	if v.Writable || v.CanAutomate || len(v.Issues) != 1 || v.Issues[0]["code"] != "gameplay_state_unavailable" {
		t.Fatal("missing historical definition was writable", v.Issues)
	}
	if _, err := l.SetStateValue(card, id, v.Revision, "/day", "4"); !errors.Is(err, errStateProtected) {
		t.Fatal(err)
	}
	raw, err := l.Export(card, id)
	if err != nil || !bytes.Contains(raw, []byte(`"vendor":"preserved"`)) {
		t.Fatal("metadata lost", err)
	}
	copied, err := l.New(card, "", string(raw))
	if err != nil || stateRead(t, l, card, copied.ID).Writable {
		t.Fatal("lost gameplay guard on export", err)
	}
}

func TestLegacyRootedGroupProtection(t *testing.T) {
	source := legacyGroupFixture(t)
	fixtureSQL(t, source, `UPDATE group_chats SET initial_state='{"dshgoSecretRuntime":{"private":"sql-only"}}' WHERE chat_id='group'`)
	l, card, id, nodes := migrateStory(t, source, "group")
	raw, err := l.Export(card, id)
	if err != nil || !nodes.protectedBranch(0) || bytes.Contains(encoded(nodes), []byte("sql-only")) || bytes.Contains(raw, []byte("sql-only")) {
		t.Fatal("initial protection lost or private ledger copied", err)
	}
	copied, err := parseTree(raw)
	if err != nil || !copied.protectedBranch(0) {
		t.Fatal("missing portable protection", err)
	}
}
