package tavern

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func legacyPackFixture(t *testing.T, installed string) string {
	t.Helper()
	source := legacyV5(t)
	fixtureSQL(t, source, packSchema+fmt.Sprintf("INSERT INTO gameplay_packs VALUES('%s','sea');", installed))
	for _, version := range []string{"1", "2"} {
		raw := libraryPack(t, "sea", version, "map")
		pack, err := decodePack(raw)
		if err != nil {
			t.Fatal(err)
		}
		fixtureSQL(t, source, fmt.Sprintf(`INSERT INTO gameplay_pack_versions VALUES
			('%s','%s',CAST(X'%x' AS TEXT),'%s',X'%x','{"historical":true}',1,0)`,
			installed, version, pack.manifestRaw, pack.digest, raw))
	}
	return source
}

func TestLegacyPackMerge(t *testing.T) {
	ctx := t.Context()
	l := &Library{dir: t.TempDir()}
	first, err := l.ImportPack(ctx, libraryPack(t, "sea", "1", "map"))
	if err != nil {
		t.Fatal(err)
	}
	source := legacyPackFixture(t, "other")
	preview, err := l.Preview(ctx, source)
	if err != nil || preview.Packs != 1 || preview.Skipped != 1 {
		t.Fatal(preview, err)
	}
	receipt, err := l.RemovePack(first.Version.Ref, first.Version.Availability, "mine")
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Confirm(ctx, preview.ID); !errors.Is(err, errStale) {
		t.Fatal("unchanged count hid a local removal", err)
	}
	preview, err = l.Preview(ctx, source)
	if err != nil || preview.Packs != 1 {
		t.Fatal(preview, err)
	}
	if err = l.Confirm(ctx, preview.ID); err != nil {
		t.Fatal(err)
	}
	versions, err := l.Packs(true)
	if err != nil || len(versions) != 2 || versions[0].Ref != first.Version.Ref || !versions[0].Removed ||
		versions[1].Ref.InstalledPackID != first.Version.Ref.InstalledPackID || versions[1].Inspection["historical"] != true {
		t.Fatal("merge lost identity or metadata", err)
	}
	if replay, err := l.RemovePack(first.Version.Ref, first.Version.Availability, "mine"); err != nil || replay != receipt {
		t.Fatal("local receipt lost", err)
	}
	again, err := l.Preview(ctx, source)
	if err != nil || again.Packs != 0 || again.Skipped != preview.Skipped+preview.Cards+preview.Books+preview.Chats+preview.Packs {
		t.Fatal(again, err)
	}
}

func TestLegacyPackPublicationRollback(t *testing.T) {
	ctx := t.Context()
	l := &Library{dir: t.TempDir()}
	existing, err := l.ImportPack(ctx, libraryPack(t, "local", "1", "mine"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(l.dir, packDBName)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	source := legacyPackFixture(t, existing.Version.Ref.InstalledPackID)
	stage, err := os.MkdirTemp(l.dir, ".migration-")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := l.prepare(ctx, source, stage)
	if err != nil || plan.preview.Packs != 2 {
		t.Fatal(err)
	}
	if content, err := os.ReadFile(path); err != nil || !bytes.Equal(content, before) {
		t.Fatal("preview changed database", err)
	}
	plan.moves = append(plan.moves, move{filepath.Join(stage, "missing"), filepath.Join(l.dir, "other")})
	if err = plan.publish(ctx); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expected late failure", err)
	}
	if content, err := os.ReadFile(path); err != nil || !bytes.Equal(content, before) {
		t.Fatal("rollback changed database", err)
	}
	preview, err := l.Preview(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.Confirm(ctx, preview.ID); err != nil {
		t.Fatal(err)
	}
	versions, err := l.Packs(true)
	if err != nil || len(versions) != 3 || versions[0].Ref != existing.Version.Ref ||
		versions[0].Ref.InstalledPackID == versions[1].Ref.InstalledPackID ||
		versions[1].Ref.InstalledPackID != versions[2].Ref.InstalledPackID {
		t.Fatal("install ID collision", err)
	}
}

func TestLegacyPackInvalid(t *testing.T) {
	for name, statement := range map[string]string{
		"partial":        "DROP TABLE gameplay_pack_versions",
		"view":           "ALTER TABLE gameplay_packs RENAME TO original; CREATE VIEW gameplay_packs AS SELECT * FROM original",
		"mismatch":       "UPDATE gameplay_pack_versions SET digest='bad' WHERE pack_version='2'",
		"manifest":       "UPDATE gameplay_pack_versions SET manifest_raw='{}'",
		"diagnostics":    "UPDATE gameplay_pack_versions SET inspection_json='null'",
		"broken archive": "UPDATE gameplay_pack_versions SET original_zip=X'00'",
		"identity":       "UPDATE gameplay_packs SET external_pack_id='wrong'",
	} {
		t.Run(name, func(t *testing.T) {
			l := &Library{dir: t.TempDir()}
			source := legacyPackFixture(t, "first")
			fixtureSQL(t, source, statement)
			if _, err := l.Preview(t.Context(), source); !errors.Is(err, errDatabase) {
				t.Fatal(err)
			}
			if files, err := os.ReadDir(l.dir); err != nil || len(files) != 0 {
				t.Fatal("partial migration", err)
			}
		})
	}
	l := &Library{dir: t.TempDir()}
	source := legacyPackFixture(t, "second")
	if _, err := l.ImportPack(t.Context(), libraryPack(t, "sea", "2", "conflict")); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Preview(t.Context(), source); !errors.Is(err, errPackConflict) {
		t.Fatal(err)
	}
	if versions, err := l.Packs(true); err != nil || len(versions) != 1 {
		t.Fatal("partial import before conflict", err)
	}
}

func TestLegacyPackReplaceWithGlobals(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	ctx := t.Context()
	if _, err := l.ImportPack(ctx, libraryPack(t, "local", "1", "prior")); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(l.dir, packDBName)
	before, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	source := legacyPackFixture(t, "other")
	plan, err := l.prepare(ctx, source, t.TempDir())
	if err != nil || !plan.replacePackCatalog {
		t.Fatal("expected replacement", err)
	}
	for _, item := range plan.moves {
		if item.from == dest || item.to == dest {
			t.Fatal("live database must not be moved aside")
		}
	}
	plan.globals = fields{"shared": []byte("2")}
	fixtureFile(t, filepath.Join(l.dir, globalsFile), []byte(`{"shared":1}`))
	if err := plan.publish(ctx); !errors.Is(err, errStale) {
		t.Fatal("expected late conflict", err)
	}
	if raw, err := os.ReadFile(dest); err != nil || !bytes.Equal(raw, before) {
		t.Fatal("original catalog missing", err)
	}
	plan, err = l.prepare(ctx, source, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	plan.globals = fields{"new": []byte("3")}
	if err := plan.publish(ctx); err != nil {
		t.Fatal(err)
	}
	if all, err := l.Packs(true); err != nil || len(all) != 3 {
		t.Fatal("missing catalog entries", err)
	}
	if globals, err := l.globalVars(); err != nil || len(globals) != 2 {
		t.Fatal("missing globals", err)
	}
}
