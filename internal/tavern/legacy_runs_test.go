package tavern

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"
)

func TestLegacyRuns(t *testing.T) {
	source := legacyV5(t)
	fixtureSQL(t, source, `
		INSERT INTO chats(id,character_id,title,created_at,updated_at)
		VALUES ('elsewhere','card','另一局',1,2);
		INSERT INTO nodes(id,chat_id,parent_id,depth,role,speaker,text,at) VALUES
		('outside','elsewhere',NULL,1,'user','游客','别处',1),
		('gone','story','root',2,'character','风铃','已删',2);
		UPDATE chats SET selected_root_id='outside',current_leaf_id='outside' WHERE id='elsewhere';
		INSERT INTO deleted_subtrees(id,chat_id,root_node_id,revision_after) VALUES('undo','story','gone',1);
		UPDATE nodes SET deleted_by='undo' WHERE id='gone';
		INSERT INTO agent_runs(id,chat_id,node_id,kind,at,usage,result_json) VALUES
		('z-private-marker','story','a','state.user',1700000000001,'{"private-marker":1}',
		 '{"path":"/private-marker","value":"private-marker"}'),
		('foreign','elsewhere','outside','state.terminal',1700000000003,NULL,'{}'),
		('bad-time','story','b','state.user','broken',NULL,'{}'),
		('bad-result','story','b','state.user',1700000000002,NULL,'broken'),
		('a','story','b','state.tool',1700000000001,NULL,
		 '{"committed":false,"changes":[{"new":"private-marker"}],"issues":[{"message":"private-marker"}],
		   "effects":[{}],"receipts":[{"accepted":true},{"accepted":false}]}'),
		('deleted','story','gone','director.secret_proposal',1700000000002,NULL,'{"secret":"private-marker"}'),
		('unanchored','story',NULL,'private-marker',100,NULL,NULL),
		('cross-chat','story','outside','story.rules',1,NULL,'{}');
	`)
	l, card, id, nodes := migrateStory(t, source, "story")
	want := []AgentRun{
		{Kind: "state.user", At: 1700000000001, Node: 2, Committed: true, Changes: 1},
		{Kind: "state.tool", At: 1700000000001, Node: 3, Changes: 1, Issues: 1, Effects: 1, Accepted: 1, Rejected: 1},
		{Kind: "director.secret_proposal", At: 1700000000002, Committed: true},
		{Kind: "other", At: 100, Committed: true},
		{Kind: "story.rules", At: 1, Committed: true},
	}
	if !slices.Equal(nodes[0].Runs, want) || len(nodes) != 6 {
		t.Fatal("wrong insertion order, physical anchor or run summary")
	}
	export, err := l.Export(card, id)
	if err != nil || bytes.Contains(encoded(nodes), []byte("private-marker")) ||
		bytes.Contains(export, []byte("private-marker")) || bytes.Contains(export, []byte("director.secret_proposal")) {
		t.Fatal("private audit data was persisted or exported")
	}
	want[1].Current = true
	runs, err := l.AgentRuns(card, id)
	if err != nil || !slices.Equal(runs, []AgentRun{want[2], want[1], want[0], want[3], want[4]}) {
		t.Fatal("presentation lost milliseconds, insertion ties or active branch")
	}
	if _, err := l.Change(card, id, 2, "select", ""); err != nil {
		t.Fatal(err)
	}
	runs, err = l.AgentRuns(card, id)
	if err != nil || len(runs) != 5 || runs[1].Current || !runs[2].Current || runs[2].Node != 2 {
		t.Fatal("selecting a sibling rewrote audit anchors")
	}
}

func TestLegacyRunsOptional(t *testing.T) {
	for name, sql := range map[string]string{
		"empty":           "",
		"absent":          "DROP TABLE agent_runs",
		"missing columns": "DROP TABLE agent_runs; CREATE TABLE agent_runs(id TEXT)",
		"invalid results": `INSERT INTO agent_runs(id,chat_id,kind,at,result_json) VALUES
			('invalid','story','state.tool',1,'{"committed":false'),
			('null','story','state.tool',2,'null'),
			('list','story','state.tool',3,'[]'),
			('empty','story','state.tool',4,'')`,
	} {
		t.Run(name, func(t *testing.T) {
			source := legacyV5(t)
			if sql != "" {
				fixtureSQL(t, source, sql)
			}
			_, _, _, nodes := migrateStory(t, source, "story")
			if len(nodes) != 6 || nodes[0].Runs != nil || nodes.leaf() != 5 {
				t.Fatal("missing or unreadable audit affected the chat")
			}
		})
	}
}

func TestLegacyRunsCancelled(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if runs, err := readLegacyRuns(ctx, db, "story", nil); !errors.Is(err, context.Canceled) || runs != nil {
		t.Fatal("abandoned audit read returned a result")
	}
}
