package tavern

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Force a cache spill, then exit before committing. Copying the main file
// alone would let the old journal roll back a later, successful migration.
func TestLegacyPackInterruptedWriter(t *testing.T) {
	if dir := os.Getenv("DSH_TEST_PACK_SPILL"); dir != "" {
		db, err := openPackDB(dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("PRAGMA cache_size=5; PRAGMA cache_spill=1; PRAGMA journal_mode=DELETE"); err != nil {
			t.Fatal(err)
		}
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec("UPDATE gameplay_pack_versions SET removed=1,availability_revision=2"); err != nil {
			t.Fatal(err)
		}
		for i := range 8 {
			if _, err := tx.Exec("INSERT INTO gameplay_operations VALUES('test',?,'kind',zeroblob(32768),'{}')", i); err != nil {
				t.Fatal(err)
			}
		}
		os.Exit(42)
	}
	ctx := t.Context()
	l := &Library{dir: t.TempDir()}
	prior, err := l.ImportPack(ctx, libraryPack(t, "local", "1", "first"))
	if err != nil {
		t.Fatal(err)
	}
	source := legacyPackFixture(t, "other")
	p, err := l.Preview(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestLegacyPackInterruptedWriter$")
	cmd.Env = append(os.Environ(), "DSH_TEST_PACK_SPILL="+l.dir)
	var exit *exec.ExitError
	if err := cmd.Run(); !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatal("failed to interrupt SQLite writer", err)
	}
	journal := filepath.Join(l.dir, packDBName+"-journal")
	if info, err := os.Stat(journal); err != nil || info.Size() == 0 {
		t.Fatal("missing rollback journal", err)
	}
	if err := l.Confirm(ctx, p.ID); !errors.Is(err, errPackRecovery) {
		t.Fatal("published over an uncommitted transaction", err)
	}
	if _, err := l.Preview(ctx, source); !errors.Is(err, errPackRecovery) {
		t.Fatal("copied an inconsistent catalog", err)
	}
	recovered, err := l.Packs(true)
	if err != nil || len(recovered) != 1 || recovered[0].Removed || recovered[0].Ref != prior.Version.Ref {
		t.Fatal("expected SQLite to recover original", err)
	}
	p, err = l.Preview(ctx, source)
	if err != nil || p.Packs != 2 {
		t.Fatal("recovered preview", err)
	}
	if err := l.Confirm(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	reopened := &Library{dir: l.dir}
	rows, err := reopened.Packs(true)
	if err != nil || len(rows) != 3 || rows[0].Removed {
		t.Fatal("lost catalog after reopening", err)
	}
}

func TestLegacyPackPendingWAL(t *testing.T) {
	lib := &Library{dir: t.TempDir()}
	source := legacyPackFixture(t, "other")
	path := filepath.Join(lib.dir, packDBName+"-wal")
	fixtureFile(t, path, []byte("unmerged"))
	if _, err := lib.Preview(t.Context(), source); !errors.Is(err, errPackRecovery) {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "unmerged" {
		t.Fatal("unmerged WAL changed", err)
	}
}
