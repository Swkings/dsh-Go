package live2d

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func namedModel(name string) []packEntry {
	files := completePack()
	for i, entry := range files {
		if entry.name == "character/character.json" {
			files[i].data = strings.Replace(entry.data, "鲸鱼娘", name, 1)
		}
	}
	return files
}

func activeModel(t *testing.T, root string) *Pack {
	t.Helper()
	p, err := openPack(root, fixturePin)
	if err == errNotInstalled {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for _, name := range []string{receipt, "../" + fallback} {
		if _, err := p.Open(name); err == nil {
			t.Fatal("local receipt exposed to stage")
		}
	}
	return &p.info
}

func addModel(t *testing.T, root, name string) {
	t.Helper()
	current := activeModel(t, root)
	if _, err := installPack(t.Context(), root, writeZIP(t, namedModel(name)), root, fixturePin, current); err != nil {
		t.Fatal(err)
	}
}

func roster(t *testing.T, root, active string, others ...string) []Character {
	t.Helper()
	p := activeModel(t, root)
	if (p == nil && active != "") || (p != nil && p.Name != active) {
		t.Fatalf("want active %q, got %v", active, p)
	}
	list, err := Shelf(root, p)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, item := range list {
		if item.Ticket == "" || item.Author != "某人" {
			t.Fatal("missing local display or selection")
		}
		names = append(names, item.Name)
	}
	if !slices.Equal(names, others) {
		t.Fatalf("want %v on shelf, got %v", others, names)
	}
	return list
}

func selectModel(t *testing.T, root string, item Character, remove bool) {
	t.Helper()
	if err := changeShelf(t.Context(), root, activeModel(t, root), item.Ticket, fixturePin, remove); err != nil {
		t.Fatal(err)
	}
}

func TestCompanionRoster(t *testing.T) {
	root := t.TempDir()
	// A previously installed pack without a receipt must remain usable.
	first := fixtureInstall(t, root, root, namedModel("A"))
	addModel(t, root, "B")
	a := roster(t, root, "B", "A")[0]
	if a.Revision != first.Revision {
		t.Fatal("shelving changed the model")
	}
	addModel(t, root, "C")
	list := roster(t, root, "C", "B", "A")
	if list[1].Key != a.Key {
		t.Fatal("unstable local identity")
	}
	for _, remove := range []bool{false, true} {
		if err := changeShelf(t.Context(), root, activeModel(t, root), a.Ticket, fixturePin, remove); err != errStale {
			t.Fatalf("stale choice after changing active character: %v", err)
		}
	}
	selectModel(t, root, list[1], false)
	if *activeModel(t, root) != *first {
		t.Fatal("round-trip changed character or runtime bytes")
	}
	list = roster(t, root, "A", "C", "B")
	selectModel(t, root, list[0], false)
	list = roster(t, root, "C", "A", "B")
	if list[0].Key != a.Key {
		t.Fatal("switch lost character identity")
	}
	// An explicit replacement changes only the active pack.
	fixtureInstall(t, root, root, namedModel("D"))
	list = roster(t, root, "D", "A", "B")
	selectModel(t, root, list[1], true)
	roster(t, root, "D", "A")
	if err := Remove(root); err != nil {
		t.Fatal(err)
	}
	a = roster(t, root, "", "A")[0]
	selectModel(t, root, a, false)
	roster(t, root, "A")
}

func TestCompanionRosterDuplicateNames(t *testing.T) {
	root := t.TempDir()
	addModel(t, root, "A")
	addModel(t, root, "A")
	addModel(t, root, "A")
	list := roster(t, root, "A", "A", "A")
	if list[0].Key == list[1].Key || list[0].Ticket == list[1].Ticket {
		t.Fatal("a ZIP or a name supplied identity")
	}
	selectModel(t, root, list[1], true)
	if roster(t, root, "A", "A")[0].Key != list[0].Key {
		t.Fatal("removed the other installation")
	}
}

func TestCompanionRosterFailure(t *testing.T) {
	root := t.TempDir()
	addModel(t, root, "A")
	addModel(t, root, "B")
	a := roster(t, root, "B", "A")[0]
	current := activeModel(t, root)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := changeShelf(cancelled, root, current, a.Ticket, fixturePin, false); err != errCancelled {
		t.Fatal(err)
	}
	if err := changeShelf(t.Context(), root, current, "../pack", fixturePin, false); err != errStale {
		t.Fatal(err)
	}
	bad := namedModel("C")
	bad[len(bad)-1].data = "untrusted runtime"
	if _, err := installPack(t.Context(), root, writeZIP(t, bad), root, fixturePin, current); err != errRuntime {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "shelf", a.Key, fixtureCore), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := changeShelf(t.Context(), root, current, a.Ticket, fixturePin, false); err != errRuntime {
		t.Fatal(err)
	}
	roster(t, root, "B", "A")
	if err := os.WriteFile(filepath.Join(root, "shelf", a.Key, fixtureCore), []byte("core"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "shelf", a.Key, "character", "wave.exp3.json"), []byte(`{"ok":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := changeShelf(t.Context(), root, current, a.Ticket, fixturePin, true); err != errStale {
		t.Fatal("deleted a changed model", err)
	}
	roster(t, root, "B", "A")
}

func TestCompanionRosterRecovery(t *testing.T) {
	for _, step := range []string{"before", "between", "after", "install"} {
		t.Run(step, func(t *testing.T) {
			root := t.TempDir()
			addModel(t, root, "A")
			addModel(t, root, "B")
			a := roster(t, root, "B", "A")[0]
			selectModel(t, root, a, false)
			b := roster(t, root, "A", "B")[0]
			restore := b.Key
			if step == "install" {
				restore = a.Key
				if err := os.Mkdir(filepath.Join(root, "pack.staging"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(root, fallback), []byte(restore), 0600); err != nil {
				t.Fatal(err)
			}
			pack := filepath.Join(root, "pack")
			if step != "before" {
				if err := os.Rename(pack, filepath.Join(root, "shelf", a.Key)); err != nil {
					t.Fatal(err)
				}
			}
			if step == "after" {
				if err := os.Rename(filepath.Join(root, "shelf", b.Key), pack); err != nil {
					t.Fatal(err)
				}
			}
			if step == "before" || step == "install" {
				roster(t, root, "A", "B")
			} else {
				roster(t, root, "B", "A")
			}
			for _, name := range []string{fallback, "pack.staging"} {
				if _, err := os.Lstat(filepath.Join(root, name)); !os.IsNotExist(err) {
					t.Fatal("recovery left", name)
				}
			}
		})
	}
}

func TestCompanionRosterUnsafeFallback(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, fallback), []byte("../other"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(root); err != errUnsafe {
		t.Fatal("unsafe directory from recovery", err)
	}
	if err := os.WriteFile(filepath.Join(root, fallback), []byte(strings.Repeat("a", 32)), 0600); err != nil {
		t.Fatal(err)
	}
	elsewhere := t.TempDir()
	if err := os.Symlink(elsewhere, filepath.Join(root, "shelf")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if _, err := Inspect(root); err != errStorage {
		t.Fatal("followed symlink while restoring", err)
	}
}

func TestCompanionRosterDamagedRemoval(t *testing.T) {
	root := t.TempDir()
	addModel(t, root, "A")
	addModel(t, root, "B")
	a := roster(t, root, "B", "A")[0]
	if err := os.Remove(filepath.Join(root, "shelf", a.Key, fixtureCore)); err != nil {
		t.Fatal(err)
	}
	selectModel(t, root, a, true)
	roster(t, root, "B")
}

func TestCompanionRosterRollback(t *testing.T) {
	root := t.TempDir()
	addModel(t, root, "A")
	current := activeModel(t, root)
	home, err := openHome(root, false)
	if err != nil {
		t.Fatal(err)
	}
	// The chosen directory vanished after review, before its final rename.
	err = promote(home, current, strings.Repeat("b", 32))
	home.Close()
	if err != errStorage {
		t.Fatal("missing model accepted", err)
	}
	roster(t, root, "A")
}
