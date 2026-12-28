package tavern

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The same closed SQLite file moves between two isolated libraries. The
// binding receipts are portable, while each engine owns its own cast journal.
func TestDartTavernBindingReferences(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	dir := t.TempDir()
	l := &Library{dir: t.TempDir()}
	defer l.Close()
	dartDB, goDB := filepath.Join(dir, "tavern.sqlite3"), filepath.Join(l.dir, packDBName)
	run := func(step string) dartBindingResult {
		t.Helper()
		if step != "seed" {
			if err := os.Rename(goDB, dartDB); err != nil {
				t.Fatal(err)
			}
		}
		result := dartBindings(t, root, dir, "wails_binding_refs.dart", step)
		if err := os.Rename(dartDB, goDB); err != nil {
			t.Fatal(err)
		}
		return result
	}
	same := func(a, b any) bool { return bytes.Equal(encoded(a), encoded(b)) }
	checkForeign := func(live, saved PackSnapshot) {
		t.Helper()
		if live.Token != saved.Token || !same(live.Bindings, saved.Bindings) ||
			len(live.Issues) != 1 || live.Issues[0]["code"] != "cast_import_not_found" {
			t.Fatal("foreign import was adopted or its binding was lost")
		}
	}
	scope := PackScope{Kind: "global"}
	created := run("seed").Committed
	start := created.Snapshot
	if start.Token.Revision != 2 || len(start.Bindings) != 2 || len(start.Issues) != 0 {
		t.Fatal("unexpected Dart creation receipt")
	}
	target, local := start.Bindings[0], start.Bindings[1]
	id, domain := local.BindingID, start.Token.DomainID
	imports := map[string]PackCastRef{"card": {domain, "dart-card"}}
	create := PackEdit{Kind: "create", ClientKey: "local", PackRef: &local.PackRef,
		Aliases: map[string]string{"\uFEFFfriend": target.BindingID}, CastImports: imports}
	s := testPackStore(t, l.dir)
	live, err := s.scope(scope)
	if err != nil {
		t.Fatal(err)
	}
	checkForeign(live, start)
	if replay, err := s.updateScope(scope, PackRevision{domain, 1}, "dart-create", []PackEdit{create}, false); err != nil || !same(replay, created) {
		t.Fatal("Dart create did not replay in Go", err)
	}
	assign := PackEdit{Kind: "setCastImports", BindingID: id, Imports: imports}
	if _, err := s.updateScope(scope, start.Token, "reject-dart", []PackEdit{assign}, false); err != errPackCastMissing {
		t.Fatal("Go accepted a Dart cast without local adoption", err)
	}
	member, err := l.ImportPackMember(local.PackRef, "card", domain, "go-card")
	if err != nil {
		t.Fatal(err)
	}
	up, err := s.updateScope(scope, start.Token, "go-upgrade", []PackEdit{
		{Kind: "selectVersion", BindingID: id, PackVersion: "two"},
		{Kind: "setAliases", BindingID: id, Aliases: map[string]string{"go": target.BindingID}},
		{Kind: "setCastImports", BindingID: id, Imports: map[string]PackCastRef{"card": {domain, member.OperationID}}},
	}, false)
	if err != nil || len(up.Snapshot.Issues) != 1 || up.Snapshot.Issues[0]["code"] != "cast_source_version_mismatch" ||
		up.Snapshot.Issues[0]["characterId"] != member.CharacterID {
		t.Fatal("Go lost the original member on version change", err)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	resumed := run("resume")
	checkForeign(resumed.Before, up.Snapshot)
	if !same(resumed.Replayed, up) {
		t.Fatal("Dart failed to replay the Go receipt with the original version issue")
	}
	changed := resumed.Committed
	if len(changed.Snapshot.Issues) != 1 || changed.Snapshot.Issues[0]["code"] != "cast_source_version_mismatch" {
		t.Fatal("Dart did not preserve the older source")
	}
	s = testPackStore(t, l.dir)
	live, err = s.scope(scope)
	if err != nil {
		t.Fatal(err)
	}
	checkForeign(live, changed.Snapshot)
	replace := []PackEdit{{Kind: "setAliases", BindingID: id, Aliases: map[string]string{"dart": target.BindingID}}, assign}
	if replay, err := s.updateScope(scope, up.Snapshot.Token, "dart-replace", replace, false); err != nil || !same(replay, changed) {
		t.Fatal("Dart replacement did not replay in Go", err)
	}
	clear, err := s.updateScope(scope, live.Token, "go-clear", []PackEdit{
		{Kind: "setAliases", BindingID: id, Aliases: map[string]string{}},
		{Kind: "setCastImports", BindingID: id, Imports: map[string]PackCastRef{}},
	}, false)
	if err != nil || !clear.Changed || len(clear.Snapshot.Issues) != 0 {
		t.Fatal("clearing a foreign reference failed", err)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	last := run("clear")
	if !same(last.Before, clear.Snapshot) || !same(last.Replayed, clear) {
		t.Fatal("Dart could not read and replay explicitly empty maps")
	}
}
