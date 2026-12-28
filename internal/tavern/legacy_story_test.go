package tavern

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func migrateStory(t *testing.T, source, chat string) (*Library, string, string, tree) {
	t.Helper()
	l := &Library{dir: t.TempDir()}
	p, err := l.Preview(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.Confirm(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	card, id := legacyID("card", "card"), legacyID("chat", chat)
	path, err := l.path(card, id)
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	return l, card, id, nodes
}

func TestLegacyStoryState(t *testing.T) {
	source := legacyGroupFixture(t)
	fixtureFile(t, filepath.Join(source, "characters", "card", "card.json"), []byte(storyCard))
	var cardData struct {
		Data struct{ Extensions struct{ DSHGo fields } }
	}
	if err := json.Unmarshal([]byte(storyCard), &cardData); err != nil {
		t.Fatal(err)
	}
	def := storyFor(cardData.Data.Extensions.DSHGo)
	runtime := string(encoded(def.settle(nil, false, nil, "initial")["runtime"]))
	const doc = `{"dshgo":{"ready":true,"large":9007199254740993}}`
	fixtureSQL(t, source, `
		INSERT INTO node_states(node_id,full_json) VALUES
		('host','{"dshgoStoryRuntime":`+runtime+`,"messageVariables":{},"dshgoStateRuntime":{"version":1},"private":"unrelated"}');
		INSERT INTO node_states(node_id,delta_json) VALUES
		('user','[{"op":"replace","path":"/messageVariables","value":`+doc+`}]'),
		('left','[{"op":"remove","path":"/messageVariables"},{"op":"replace","path":"/dshgoStoryRuntime","value":null},{"op":"add","path":"/dshgoPackDefinitionConfigId","value":"old"}]'),
		('right','[]');
		UPDATE nodes SET extra='{"dshgo":{"tavernState":{}}}' WHERE id='user';
	`)
	l, card, id, nodes := migrateStory(t, source, "group")
	if nodes[2].macroState() == nil || len(nodes.storyState(2)) != 0 {
		t.Fatal("portable override was merged with SQL")
	}
	right := nodes[4].macroState()
	if string(right["messageVariables"]) != doc || string(right["dshgoStateRuntime"]) != `{"version":1}` || right["private"] != nil {
		t.Fatal("delta did not use the physical parent state")
	}
	s, err := l.Director(card, id)
	if err != nil || s.Story["initialized"] != true || fmt.Sprint(s.Story["actTurns"]) != "1" {
		t.Fatal(s, err)
	}
	left := nodes[3].macroState()
	if left["messageVariables"] != nil || string(left[storyKey]) != "null" || string(left["dshgoPackDefinitionConfigId"]) != `"old"` {
		t.Fatal("removed and explicitly null fields were not preserved")
	}
	if _, err = l.Change(card, id, 3, "select", ""); err != nil {
		t.Fatal(err)
	}
	if s, err = l.Director(card, id); err != nil || s.Story["unresolved"] != true {
		t.Fatal(s, err)
	}
}

func TestLegacyStoryProtection(t *testing.T) {
	source := legacyV5(t)
	fixtureSQL(t, source, `
		INSERT INTO node_states(node_id,full_json) VALUES
		('root','{"dshgoSecretRuntime":{"private":"sql-only"},"messageVariables":{"dshgo":{}}}'),
		('b1','{}');
		INSERT INTO node_states(node_id,delta_json) VALUES
		('a','[{"op":"remove","path":"/dshgoSecretRuntime"}]'),('b','[]');
	`)
	l, card, id, nodes := migrateStory(t, source, "story")
	for i := 1; i < len(nodes); i++ {
		if !nodes[i].FullState || nodes[i].ProtectedState != (i == 1 || i == 3) {
			t.Fatalf("wrong snapshot or protection on node %d", i)
		}
		if (nodes.storyState(i)["messageVariables"] != nil) != (i <= 3) {
			t.Fatalf("wrong physical reset on node %d", i)
		}
	}
	out, err := l.Export(card, id)
	if err != nil || strings.Contains(string(out), "sql-only") || strings.Contains(string(encoded(nodes)), "sql-only") {
		t.Fatal("secret payload copied into migrated chat", err)
	}
}

func TestLegacyStoryProtectionFlag(t *testing.T) {
	source := legacyV5(t)
	fixtureSQL(t, source, `
		INSERT INTO node_states(node_id,full_json) VALUES
		('root','{"dshgoDirectorProtected":true}');
		INSERT INTO node_states(node_id,delta_json) VALUES
		('a','[{"op":"remove","path":"/dshgoDirectorProtected"}]'),
		('b','[{"op":"replace","path":"/dshgoDirectorProtected","value":false}]'),
		('b1','[{"op":"add","path":"/dshgoDirectorProtected","value":true}]');
	`)
	l, card, id, nodes := migrateStory(t, source, "story")
	for i, n := range nodes[1:] {
		if n.protected(n.macroState()) != (i == 0 || i == 4) {
			t.Fatalf("lost protection change on node %d", i+1)
		}
	}
	if v := stateRead(t, l, card, id); v.Writable || v.ValueExists || v.ValueJSON != "" {
		t.Fatal("protected branch returned state")
	}
}
