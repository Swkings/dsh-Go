package tavern

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestLegacyDirectorMemoryGrant(t *testing.T) {
	source := legacyV5(t)
	fixtureSQL(t, source, `
		INSERT INTO memories VALUES
		('private-id','story','{"comment":"private-title","content":"private-body","pinned":true}'),
		('a','story','{"keywords":["private-key"],"content":"private-2","expiresAt":null}'),
		('expired','story','{"expiresAt":1}'),('unavailable','story','{private-invalid');
		UPDATE chats SET settings='{"director":{"memoryEnabled":true}}',
			metadata='{"variables":{"memoryEnabled":true}}';`)
	l := &Library{dir: t.TempDir()}
	p, err := l.Preview(t.Context(), source)
	if err != nil || p.DirectorMemories != 2 || bytes.Contains(encoded(p), []byte("private-")) {
		t.Fatal("missing count or leaked data", err)
	}
	if err = l.Confirm(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	card, id := legacyID("card", "card"), legacyID("chat", "story")
	path, _ := l.path(card, id)
	nodes, err := readTree(path)
	if err != nil || nodes[0].Memories == nil || nodes[0].Memories.Rows[0].ID != "private-id" {
		t.Fatal("lost original row order", err)
	}
	state, err := l.SetDirector(card, id, true, 3)
	if err != nil || state.MemoryEnabled || state.MemoryCount != 2 {
		t.Fatal("automatic director or metadata granted access", err)
	}
	state, err = l.SetDirectorMemory(card, id, true)
	if err != nil || !state.MemoryEnabled || !state.Enabled || state.Every != 3 ||
		bytes.Contains(encoded(state), []byte("private-")) {
		t.Fatal("independent grant", err)
	}
	for _, export := range []func(string, string) ([]byte, error){l.Export, l.Original} {
		raw, err := export(card, id)
		if err != nil || bytes.Contains(raw, []byte("private-")) {
			t.Fatal("portable output disclosed memory", err)
		}
		clone, err := l.New(card, "", string(raw))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = l.SetDirectorMemory(card, clone.ID, true); !errors.Is(err, errDirectorMemoryUnavailable) {
			t.Fatal("portable output transferred authority", err)
		}
	}
	fixtureSQL(t, source, `INSERT INTO memories VALUES('extra','story','{"pinned":true}')`)
	reopened := &Library{dir: l.dir}
	p, err = reopened.Preview(t.Context(), source)
	if err != nil || p.DirectorMemories != 0 || p.Chats != 0 {
		t.Fatal("counted an existing chat", err)
	}
	if err = reopened.Confirm(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	state, err = reopened.Director(card, id)
	if err != nil || !state.MemoryEnabled || state.MemoryCount != 2 {
		t.Fatal("authorization extended to new rows", err)
	}
	state, err = reopened.SetDirectorMemory(card, id, false)
	if err != nil || state.MemoryEnabled || !state.Enabled {
		t.Fatal("revoke changed automatic mode", err)
	}
}

func TestLegacyDirectorMemoryProtected(t *testing.T) {
	source := legacyV5(t)
	fixtureSQL(t, source, `
		INSERT INTO memories VALUES('secret','story','{"pinned":true}');
		UPDATE nodes SET extra='{"dshgo":{"tavernState":{"dshgoSecretRuntime":{}}}}' WHERE id='b1';`)
	l, card, id, _ := migrateStory(t, source, "story")
	if _, err := l.SetDirectorMemory(card, id, true); !errors.Is(err, errDirectorProtected) {
		t.Fatal("granted on protected path", err)
	}
	if _, err := l.Change(card, id, 2, "select", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := l.SetDirectorMemory(card, id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Change(card, id, 3, "select", ""); err != nil {
		t.Fatal(err)
	}
	if state, err := l.SetDirectorMemory(card, id, false); err != nil || state.MemoryEnabled {
		t.Fatal("could not revoke on protected path", err)
	}
}

func TestLegacyDirectorMemoryOrigins(t *testing.T) {
	source := legacyGroupFixture(t)
	fixtureSQL(t, source, `
		INSERT INTO memories(id,chat_id,origin,entry_json) VALUES
		('actual','group','legacy','{"constant":true}'),('other','empty','legacy','{"content":"OTHER"}');
		INSERT INTO memories(id,chat_id,origin,entry_json,origin_proposal_id,origin_logical_turn_id,
		origin_receipt_id,source_node_id,source_seq,source_epoch,source_content_version,source_validity)
		VALUES('private-tool','group','remember','{"content":"private-tool"}','p','t','r','user',1,0,1,'bound');`)
	l, card, id, nodes := migrateStory(t, source, "group")
	m := nodes[0].Memories
	if m == nil || len(m.Rows) != 1 || m.Rows[0].ID != "actual" || bytes.Contains(encoded(nodes), []byte("private-tool")) {
		t.Fatal("wrong origin or chat")
	}
	if _, err := l.SetDirectorMemory(card, id, true); err != nil {
		t.Fatal(err)
	}
	if state, err := l.Director(card, legacyID("chat", "empty")); err != nil || state.MemoryEnabled || state.MemoryCount != 1 {
		t.Fatal("permission crossed chats", err)
	}
}

func TestLegacyDirectorMemoryValidity(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if mem, err := readLegacyMemories(t.Context(), db, "c", 5, 100, nil); err != nil || mem != nil {
		t.Fatal("absent table", err)
	}
	_, err = db.Exec(`CREATE TABLE memories(id TEXT PRIMARY KEY,chat_id TEXT,entry_json TEXT);
	    INSERT INTO memories VALUES ('valid','c','{"expiresAt":101,"key":null,"keywords":["wrong"],"constant":false,
		"pinned":true,"uid":"forged","world":"forged","_dshgoInvalidMemoryJson":true}'),
		('boundary','c','{"expiresAt":100}'),('float','c','{"expiresAt":101.0}'),
		('string','c','{"expiresAt":"101"}'),('boolean','c','{"expiresAt":true}'),
		('nonfinite','c','{"extra":1e999}'),('invalid','c','[]'),('broken','c','!');`)
	if err != nil {
		t.Fatal(err)
	}
	if mem, err := readLegacyMemories(t.Context(), db, "c", 8, 100, nil); err != nil || mem != nil {
		t.Fatal("modern table missing origin", err)
	}
	m, err := readLegacyMemories(t.Context(), db, "c", 7, 100, nil)
	if err != nil || m == nil || len(m.Rows) != 1 || m.count(101) != 0 {
		t.Fatal("strict millisecond expiry", err)
	}
	entry, ok := m.Rows[0].worldEntry(m.BookID)
	if !ok || entry.uid != "valid" || entry.Constant || len(entry.Key) > 0 || worldID(entry.raw.values["world"]) != "dshgo:memory:c" {
		t.Fatal("forged identity or compatibility alias won")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = readLegacyMemories(ctx, db, "c", 7, 100, nil); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation", err)
	}
}
