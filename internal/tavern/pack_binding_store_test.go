package tavern

import (
	"bytes"
	"reflect"
	"testing"
)

func installBindingPack(t *testing.T, s packStore, version, resources string, files ...packCodecFile) PackVersion {
	t.Helper()
	manifest := `{"formatVersion":1,"packId":"fixture","packVersion":` + string(encoded(version)) + `,"resources":` + resources + `}`
	files = append(files, packCodecFile{packRoot, "\uFEFF" + manifest})
	pack, err := decodePack(packCodecZIP(t, files...))
	if err != nil {
		t.Fatal(err)
	}
	inspection, err := inspectPack(pack)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.insert(pack, inspection)
	if err != nil {
		t.Fatal(err)
	}
	return saved.Version
}

func TestPackBindingScopes(t *testing.T) {
	root := t.TempDir()
	s := testPackStore(t, root)
	first := installBindingPack(t, s, "\uFEFFone",
		`[{"kind":"asset","localId":"\uFEFFasset","path":"a"}]`, packCodecFile{"a", "one"})
	global := PackScope{Kind: "global"}
	empty, err := s.scope(global)
	if err != nil || empty.Token.DomainID != first.Availability.DomainID || empty.Token.Revision != 0 || len(empty.Bindings) != 0 {
		t.Fatal("empty scope", empty, err)
	}
	assertEmpty := func(receipts int) {
		t.Helper()
		var tables, ops int
		if s.db.QueryRow("SELECT COUNT(*) FROM sqlite_schema WHERE name IN ('gameplay_scopes','gameplay_bindings','gameplay_source_ids')").Scan(&tables) != nil ||
			s.db.QueryRow("SELECT COUNT(*) FROM gameplay_operations").Scan(&ops) != nil || tables != 0 || ops != receipts {
			t.Fatal("unexpected catalog writes", tables, ops)
		}
	}
	assertEmpty(0)
	edits := []PackEdit{
		{Kind: "create", ClientKey: "\uFEFFa", PackRef: &first.Ref},
		{Kind: "create", ClientKey: "b", PackRef: &first.Ref},
	}
	preview, err := s.updateScope(global, empty.Token, "test", edits, true)
	if err != nil || !preview.Changed || len(preview.Snapshot.Bindings) != 2 {
		t.Fatal("preview", preview, err)
	}
	assertEmpty(0)
	noop, err := s.updateScope(global, empty.Token, "test", nil, false)
	if err != nil || noop.Changed || !reflect.DeepEqual(noop.Snapshot, empty) {
		t.Fatal("empty operation", noop, err)
	}
	assertEmpty(1)
	if _, err := s.updateScope(global, empty.Token, "test", edits, true); err != nil {
		t.Fatal("preview consulted an existing receipt", err)
	}
	assertEmpty(1)
	if _, err := s.updateScope(global, empty.Token, "test", edits, false); err != errPackOperation {
		t.Fatal("lost no-op receipt", err)
	}
	const op = "\uFEFFcreate"
	created, err := s.updateScope(global, empty.Token, op, edits, false)
	if err != nil || !created.Changed || len(created.Snapshot.Bindings) != 2 || created.Snapshot.Token.Revision != 1 {
		t.Fatal("batch create", created, err)
	}
	a, b := created.Snapshot.Bindings[0], created.Snapshot.Bindings[1]
	if a.BindingID != created.CreatedBindings["\uFEFFa"] || b.BindingID != created.CreatedBindings["b"] ||
		!a.Enabled || a.BindingRevision != 1 || a.OnceEpoch != 1 || a.PackRef != first.Ref ||
		len(a.SourceMap) != 1 || len(b.SourceMap) != 1 || a.SourceMap[0].ResourceLocalID != "\uFEFFasset" ||
		a.SourceMap[0].StableID == b.SourceMap[0].StableID || a.SourceMap[0].StableID == "" {
		t.Fatal("binding-local identities", created)
	}
	if _, err := s.updateScope(global, empty.Token, "stale", nil, false); err != errPackRevision {
		t.Fatal("stale no-op", err)
	}
	if _, err := s.remove(first.Ref, first.Availability, op); err != errPackOperation {
		t.Fatal("same operation ID used for removal", err)
	}
	for _, scope := range []PackScope{{Kind: "character", TargetID: "actor"}, {Kind: "chat", TargetID: "actor"}} {
		initial, err := s.scope(scope)
		if err != nil || initial.Token != empty.Token || len(initial.Bindings) != 0 {
			t.Fatal("scope leakage", initial, err)
		}
		if _, err := s.updateScope(scope, initial.Token, "wrong-scope", []PackEdit{{Kind: "remove", BindingID: a.BindingID}}, false); err != errPackBindingMissing {
			t.Fatal("removed outside scope", err)
		}
		if _, err := s.updateScope(scope, initial.Token, scope.Kind, edits[:1], false); err != nil {
			t.Fatal("persist scope", scope, err)
		}
	}
	if _, err := s.db.Exec("UPDATE authoring_domain SET domain_id='new'"); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	s = testPackStore(t, root)
	if replay, err := s.updateScope(global, empty.Token, op, edits, false); err != nil || !bytes.Equal(encoded(replay), encoded(created)) {
		t.Fatal("historical receipt", replay, err)
	}
	if _, err := s.updateScope(global, created.Snapshot.Token, "unrecorded", nil, false); err != errPackRevision {
		t.Fatal("stale domain", err)
	}
	if current, err := s.scope(global); err != nil || current.Token.DomainID != "new" || !reflect.DeepEqual(current.Bindings, created.Snapshot.Bindings) {
		t.Fatal("scope readback", current, err)
	}
}

func TestPackBindingAtomicity(t *testing.T) {
	s := testPackStore(t, t.TempDir())
	first := installBindingPack(t, s, "first", `[{"kind":"asset","localId":"a","path":"a"}]`, packCodecFile{"a", "a"})
	target := PackScope{Kind: "chat", TargetID: "room"}
	empty, err := s.scope(target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TEMP TRIGGER reject_scope_receipt BEFORE INSERT ON gameplay_operations
		WHEN NEW.kind = 'update_scope' BEGIN SELECT RAISE(ABORT, 'reject receipt'); END`); err != nil {
		t.Fatal(err)
	}
	edits := []PackEdit{{Kind: "create", ClientKey: "a", PackRef: &first.Ref}}
	if _, err := s.updateScope(target, empty.Token, "create", edits, false); err != errPackStorage {
		t.Fatal("receipt failure", err)
	}
	if after, err := s.scope(target); err != nil || !reflect.DeepEqual(after, empty) {
		t.Fatal("partial write", after, err)
	}
	if _, err := s.db.Exec("DROP TRIGGER reject_scope_receipt"); err != nil {
		t.Fatal(err)
	}
	saved, err := s.updateScope(target, empty.Token, "create", edits, false)
	if err != nil {
		t.Fatal(err)
	}
	id := saved.CreatedBindings["a"]
	for _, invalid := range [][]PackEdit{
		{edits[0], edits[0]},
		{{Kind: "setAliases", BindingID: id}},
		{{Kind: "setCastImports", BindingID: id}},
		{{Kind: "setEnabled", BindingID: id}},
		{{Kind: "resetOnce", BindingID: id}, {Kind: "resetOnce", BindingID: id}},
		{{Kind: "remove", BindingID: id}, {Kind: "reorder", BindingIDs: []string{}}},
	} {
		if _, err := s.updateScope(target, saved.Snapshot.Token, "invalid", invalid, false); err != errPackEdit {
			t.Fatal("invalid batch", invalid, err)
		}
	}
	if after, err := s.scope(target); err != nil || !reflect.DeepEqual(after, saved.Snapshot) {
		t.Fatal("failed edit changed the scope", after, err)
	}
}
