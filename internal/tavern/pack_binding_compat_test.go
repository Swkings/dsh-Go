package tavern

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

type dartBindingResult struct {
	Before    PackSnapshot
	Replayed  PackReceipt
	Committed PackReceipt
}

func dartBindings(t *testing.T, root, dir, tool, step string) dartBindingResult {
	t.Helper()
	path := filepath.Join(dir, step+".json")
	cmd := exec.CommandContext(t.Context(), "dart", "run", "tool/"+tool, step, dir, path)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "DART_SUPPRESS_ANALYTICS=true")
	if err := cmd.Run(); err != nil {
		t.Fatalf("Dart bindings %s failed: %v", step, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var result dartBindingResult
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&result); err != nil {
		t.Fatal(err)
	}
	return result
}

// Both engines take turns owning one temporary Dart database. Migrating the
// catalog to a fresh domain would prevent testing the original CAS receipts.
func TestDartTavernBindings(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	dir := t.TempDir()
	open := func() packStore {
		t.Helper()
		uri := sqliteFileURI(filepath.Join(dir, "tavern.sqlite3"), "mode=rw&_pragma=foreign_keys(1)&_pragma=trusted_schema(0)")
		db, err := sql.Open("sqlite3", uri)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return packStore{db}
	}
	same := func(a, b any) bool { return bytes.Equal(encoded(a), encoded(b)) }
	scope := PackScope{Kind: "global"}
	created := dartBindings(t, root, dir, "wails_bindings.dart", "seed").Committed
	s := open()
	start, err := s.scope(scope)
	if err != nil || !same(start, created.Snapshot) || start.Token.Revision != 1 || len(start.Bindings) != 1 {
		t.Fatal("Go could not read the Dart binding", err)
	}
	first := start.Bindings[0]
	if first.PackRef.PackVersion != "\uFEFF1" || first.BindingID != created.CreatedBindings["\uFEFFcrew"] ||
		len(first.SourceMap) != 3 || first.SourceMap[0].ResourceLocalID != "\uFEFFbook" ||
		first.SourceMap[0].WIPolicy != nil || first.SourceMap[1].WIPolicy["sticky"] != json.Number("2") ||
		!same(first.SourceMap[2].WIPolicy, storyObject{}) {
		t.Fatal("Dart source identities or empty policy changed")
	}
	initial := PackRevision{DomainID: start.Token.DomainID}
	create := []PackEdit{{Kind: "create", ClientKey: "\uFEFFcrew", PackRef: &first.PackRef}}
	if replay, err := s.updateScope(scope, initial, "dart-create", create, false); err != nil || !same(replay, created) {
		t.Fatal("Go did not replay the Dart creation receipt", err)
	}
	next := first.PackRef
	next.PackVersion = "\uFEFF2"
	upgrade, err := s.updateScope(scope, start.Token, "go-upgrade", []PackEdit{
		{Kind: "selectVersion", BindingID: first.BindingID, PackVersion: next.PackVersion},
		{Kind: "create", ClientKey: "second", PackRef: &next, Enabled: new(false)},
	}, false)
	if err != nil || upgrade.Snapshot.Token.Revision != 2 || len(upgrade.Snapshot.Bindings) != 2 {
		t.Fatal("Go upgrade failed", err)
	}
	src := upgrade.Snapshot.Bindings[0].SourceMap
	if len(src) != 4 || !same(src[:3], first.SourceMap) || src[3].StableID == "" ||
		!same(src[3].WIPolicy, storyObject{"cooldown": nil}) || len(upgrade.ResourceChanges) != 6 ||
		upgrade.ResourceChanges[1]["change"] != "delay_changed" ||
		!same(upgrade.ResourceChanges[1]["after"], storyObject{"delay": nil}) {
		t.Fatal("Go failed to preserve the source ledger, explicit null or delay diff")
	}
	edits := []PackEdit{
		{Kind: "selectVersion", BindingID: first.BindingID, PackVersion: "\uFEFF3"},
		{Kind: "resetOnce", BindingID: first.BindingID},
		{Kind: "reorder", BindingIDs: []string{upgrade.CreatedBindings["second"], first.BindingID}},
	}
	token := upgrade.Snapshot.Token
	if _, err := s.updateScope(scope, token, "dart-reset", edits[:1], false); err != errPackTimerPolicy {
		t.Fatal("Go accepted a changed policy without a reset", err)
	}
	preview, err := s.updateScope(scope, token, "dart-reset", edits, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	dart := dartBindings(t, root, dir, "wails_bindings.dart", "resume")
	if !same(dart.Before, upgrade.Snapshot) || !same(dart.Replayed, upgrade) {
		t.Fatal("Dart readback or replay changed the Go operation")
	}
	if !same(dart.Committed, preview) {
		t.Fatal("Go preview disagrees with the Dart reset, removal or reorder")
	}
	s = open()
	live, err := s.scope(scope)
	if err != nil || !same(live, preview.Snapshot) || live.Token.Revision != 3 || len(live.Bindings) != 2 {
		t.Fatal("Go could not reopen the Dart edit", err)
	}
	b := live.Bindings[1]
	if b.BindingID != first.BindingID || b.OnceEpoch != 2 || len(b.SourceMap) != 4 ||
		b.SourceMap[1].StableID != src[1].StableID || b.SourceMap[1].WIPolicy["sticky"] != json.Number("3") ||
		b.SourceMap[1].WIPolicyEpoch != 2 || !same(b.SourceMap[3], src[3]) {
		t.Fatal("Dart did not retain the active and absent identities or their distinct epochs")
	}
	if replay, err := s.updateScope(scope, token, "dart-reset", edits, false); err != nil || !same(replay, preview) {
		t.Fatal("Go did not replay the Dart reset receipt", err)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, keep := range []bool{false, true} {
		t.Run(map[bool]string{false: "pause", true: "preserve"}[keep], func(t *testing.T) {
			l := &Library{dir: t.TempDir()}
			defer l.Close()
			target := PackTarget{Kind: "global"}
			preview, err := l.Preview(t.Context(), dir)
			if err != nil || preview.Packs != 3 || preview.Bindings != 2 || preview.EnabledBindings != 1 || preview.SkippedBindings != 0 {
				t.Fatal("Dart migration counts", preview, err)
			}
			before, err := l.Bindings(target)
			if err != nil || before.Token.DomainID != "" || len(before.Bindings) != 0 {
				t.Fatal("preview wrote library", err)
			}
			if keep {
				err = l.ConfirmMigration(t.Context(), preview.ID, true)
			} else {
				err = l.Confirm(t.Context(), preview.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			view, err := l.Bindings(target)
			if err != nil || len(view.Bindings) != 2 || view.Token.DomainID == live.Token.DomainID ||
				view.Token.Revision != live.Token.Revision || view.Bindings[0].Enabled || view.Bindings[1].BindingID != b.BindingID ||
				view.Bindings[1].OnceEpoch != 2 || view.Bindings[1].Enabled != keep || (view.Bindings[1].Books == 1) != keep {
				t.Fatal("fresh domain, old order, timer and explicit activation", err)
			}
			// Try the original trigger on the migrated library, including its
			// saved Dart diagnostic and the entry absent from v3.
			card, err := l.Import([]byte(`{"name":"Visitor"}`))
			if err != nil {
				t.Fatal(err)
			}
			chat, err := l.New(card.ID, "User", "")
			if err != nil {
				t.Fatal(err)
			}
			ch, prompts := promptModel(t)
			if _, err = l.Generate(t.Context(), card.ID, chat.ID, "ship", ch, Channel{}, func(string) {}); err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(encoded(<-prompts), []byte("At sea")) != keep {
				t.Fatal("migrated enabled state ignored")
			}
			again, err := l.Preview(t.Context(), dir)
			if err != nil || again.Bindings != 0 || again.SkippedBindings != 2 || again.Packs != 0 {
				t.Fatal("unexpected duplicate", again, err)
			}
		})
	}
}
