package tavern

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/vfs"
)

func testPackStore(t *testing.T, root string) packStore {
	t.Helper()
	db, err := openPackDB(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return packStore{db}
}

func storedPackFixture(t *testing.T, id, version string, assets ...packCodecFile) decodedPack {
	t.Helper()
	manifest, err := directJSON(storyObject{
		"formatVersion": 1, "packId": id, "packVersion": version, "foreign": 9007199254740993,
	})
	if err != nil {
		t.Fatal(err)
	}
	files := append(assets, packCodecFile{packRoot, "\ufeff" + manifest + "\r\n"})
	pack, err := decodePack(packCodecZIP(t, files...))
	if err != nil {
		t.Fatal(err)
	}
	return pack
}

func TestPackStoreVersions(t *testing.T) {
	root := filepath.Join(t.TempDir(), "catalog %#")
	s := testPackStore(t, root)
	const id = "\ufeff../../O'Brien #\x00"
	const version = "\ufeff 01 ' OR 1=1 -- "
	if v, err := s.lookup(id, version); err != nil || v != nil {
		t.Fatal("empty lookup", v, err)
	}
	a, b := packCodecFile{"a", "\xff\x00"}, packCodecFile{"b", "原文"}
	pack := storedPackFixture(t, id, version, a, b)
	const large = json.Number("9007199254740993")
	inspection := storyObject{"value": large}
	first, err := s.insert(pack, inspection)
	if err != nil || first.Reused || first.Version.Removed || first.Version.Ref.InstalledPackID == "" ||
		first.Version.Availability.DomainID == "" || first.Version.Availability.Revision != 1 {
		t.Fatal("initial availability", first, err)
	}
	if first.Version.ManifestRaw != pack.manifestRaw || first.Version.ExternalPackID != id || first.Version.Ref.PackVersion != version {
		t.Fatal("opaque text changed", first)
	}
	first.Version.Manifest["foreign"] = nil
	first.Version.Inspection["value"] = nil
	if inspection["value"] != large || pack.manifest["foreign"] != large {
		t.Fatal("caller maps aliased")
	}
	other, err := s.insert(storedPackFixture(t, strings.TrimPrefix(id, "\ufeff"), version), storyObject{})
	if err != nil || other.Version.Ref.InstalledPackID == first.Version.Ref.InstalledPackID {
		t.Fatal("BOM is significant", err)
	}
	next, err := s.insert(storedPackFixture(t, id, "0"), storyObject{})
	if err != nil || next.Version.Ref.InstalledPackID != first.Version.Ref.InstalledPackID || next.Version.Removed {
		t.Fatal("version identity", err)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	s = testPackStore(t, root)
	versions, err := s.list(false)
	if err != nil || len(versions) != 3 || versions[0].Ref != first.Version.Ref ||
		versions[1].Ref != next.Version.Ref || versions[2].Ref != other.Version.Ref {
		t.Fatal("pack and version insertion order", versions, err)
	}
	repacked := storedPackFixture(t, id, version, b, a)
	reused, err := s.insert(repacked, storyObject{"value": false})
	v := reused.Version
	if err != nil || !reused.Reused || v.Availability != first.Version.Availability ||
		v.ManifestRaw != pack.manifestRaw || v.Inspection["value"] != large || v.Manifest["foreign"] != large {
		t.Fatal("first import diagnostics and metadata", reused, err)
	}
	if _, err := s.insert(storedPackFixture(t, id, version, b), inspection); err != errPackConflict {
		t.Fatal("content changed", err)
	}
	for range 2 {
		raw, err := s.archive(v.Ref)
		if err != nil || !bytes.Equal(raw, pack.archive) || bytes.Equal(raw, repacked.archive) {
			t.Fatal("original archive lost", err)
		}
		raw[0]++
	}
	if _, err := s.archive(PackRef{InstalledPackID: "' OR 1=1 --", PackVersion: version}); err != errPackMissing {
		t.Fatal("unknown reference", err)
	}
}

func TestPackStoreRemoval(t *testing.T) {
	root := t.TempDir()
	s := testPackStore(t, root)
	pack := storedPackFixture(t, "pack", "v<&>")
	saved, err := s.insert(pack, storyObject{})
	if err != nil {
		t.Fatal(err)
	}
	ref, before := saved.Version.Ref, saved.Version.Availability
	const op = "\ufeffremove"
	unknown := PackRef{InstalledPackID: ref.InstalledPackID, PackVersion: "missing"}
	if _, err := s.remove(unknown, before, op); err != errPackMissing {
		t.Fatal("missing version", err)
	}
	if _, err := s.remove(ref, before, ""); err != errPackInvalid {
		t.Fatal("empty operation identity", err)
	}
	result, err := s.remove(ref, before, op)
	after := PackRevision{DomainID: before.DomainID, Revision: before.Revision + 1}
	if err != nil || result != (PackRemoval{Ref: ref, Availability: after, Changed: true, OperationID: op}) {
		t.Fatal("first receipt", result, err)
	}
	var request string
	want := fmt.Sprintf(`{"ref":{"installedPackId":"%s","packVersion":"v<&>"},"expected":{"domainId":"%s","revision":1},"operationId":"%s"}`,
		ref.InstalledPackID, before.DomainID, op)
	if err := s.db.QueryRow("SELECT request_json FROM gameplay_operations").Scan(&request); err != nil || request != want {
		t.Fatal("Dart request encoding", request, err)
	}
	if _, err := s.remove(ref, after, op); err != errPackOperation {
		t.Fatal("revision changed for replay", err)
	}
	if _, err := s.remove(unknown, before, op); err != errPackOperation {
		t.Fatal("version changed for replay", err)
	}
	if _, err := s.remove(ref, before, "stale"); err != errPackRevision {
		t.Fatal("stale revision", err)
	}
	unchanged, err := s.remove(ref, after, "remove")
	if err != nil || unchanged.Changed || unchanged.Availability != after {
		t.Fatal("already removed", unchanged, err)
	}
	reused, err := s.insert(pack, storyObject{})
	if err != nil || !reused.Reused || !reused.Version.Removed || reused.Version.Availability != after {
		t.Fatal("reimport revived a tombstone", err)
	}
	if versions, err := s.list(false); err != nil || len(versions) != 0 {
		t.Fatal("removed version visible", versions, err)
	}
	if versions, err := s.list(true); err != nil || len(versions) != 1 || !versions[0].Removed {
		t.Fatal("tombstone missing", versions, err)
	}
	if raw, err := s.archive(ref); err != nil || !bytes.Equal(raw, pack.archive) {
		t.Fatal("removed archive unavailable", err)
	}
	if _, err := s.db.Exec("UPDATE authoring_domain SET domain_id = 'new'"); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	s = testPackStore(t, root)
	current, err := s.lookup("pack", ref.PackVersion)
	if err != nil || current == nil || !current.Removed || current.Availability.DomainID != "new" {
		t.Fatal("new availability domain", current, err)
	}
	if replayed, err := s.remove(ref, before, op); err != nil || replayed != result {
		t.Fatal("old-domain receipt replay", replayed, err)
	}
	if replayed, err := s.remove(ref, after, "remove"); err != nil || replayed != unchanged {
		t.Fatal("no-change receipt replay", replayed, err)
	}
	if _, err := s.remove(ref, after, "old"); err != errPackRevision {
		t.Fatal("unrecorded old domain accepted", err)
	}
	if replayed, err := s.remove(ref, current.Availability, op); err != nil || replayed.Changed ||
		replayed.Availability != current.Availability {
		t.Fatal("operation IDs must be domain-local", replayed, err)
	}
}

func TestPackStoreAtomicWrites(t *testing.T) {
	s := testPackStore(t, t.TempDir())
	pack := storedPackFixture(t, "catalog", "1")
	if _, err := s.db.Exec(`
		CREATE TRIGGER reject_version BEFORE INSERT ON gameplay_pack_versions
		BEGIN SELECT RAISE(ABORT,'reject version'); END;
		CREATE TRIGGER reject_receipt BEFORE INSERT ON gameplay_operations
		BEGIN SELECT RAISE(ABORT,'reject receipt'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.insert(pack, storyObject{}); err != errPackStorage {
		t.Fatal("failed insert", err)
	}
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM gameplay_packs").Scan(&count); err != nil || count != 0 {
		t.Fatal("orphaned installed identity", err)
	}
	if _, err := s.db.Exec("DROP TRIGGER reject_version"); err != nil {
		t.Fatal(err)
	}
	saved, err := s.insert(pack, storyObject{})
	if err != nil {
		t.Fatal(err)
	}
	v := saved.Version
	if _, err := s.remove(v.Ref, v.Availability, "op"); err != errPackStorage {
		t.Fatal("failed receipt", err)
	}
	same, err := s.lookup("catalog", "1")
	if err != nil || same == nil || same.Removed || same.Availability != v.Availability {
		t.Fatal("partial removal", err)
	}
	if _, err := s.db.Exec("DROP TRIGGER reject_receipt"); err != nil {
		t.Fatal(err)
	}
	if receipt, err := s.remove(v.Ref, v.Availability, "op"); err != nil || !receipt.Changed {
		t.Fatal("retry after rollback", receipt, err)
	}
}

func TestPackStorePath(t *testing.T) {
	if runtime.GOOS != "windows" {
		dir := filepath.Join(t.TempDir(), "name?mode=memory&cache=shared#%00")
		testPackStore(t, dir)
		if info, err := os.Stat(filepath.Join(dir, packDBName)); err != nil || info.Size() == 0 {
			t.Fatal("path interpreted as a URI", err)
		}
	}
	root := t.TempDir()
	target := filepath.Join(t.TempDir(), "foreign")
	if err := os.WriteFile(target, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, packDBName)); err != nil {
		t.Skip("symlink unavailable", err)
	}
	if db, err := openPackDB(root); err != errPackStorage || db != nil {
		t.Fatal("followed a symlink", err)
	}
	if info, err := os.Stat(target); err != nil || info.Size() != 0 {
		t.Fatal("modified external file", err)
	}
}

type sqlitePathProbe struct {
	vfs.VFS
	path string
}

// Stop at the VFS boundary to check the actual SQLite URI parser on every OS.
func (p *sqlitePathProbe) FullPathname(name string) (string, error) {
	p.path = name
	return "", sqlite3.CANTOPEN
}

func TestSQLiteFileURI(t *testing.T) {
	probe := &sqlitePathProbe{}
	vfs.Register("tavernpath", probe)
	defer vfs.Unregister("tavernpath")
	for _, path := range []string{
		"C:/Users/甲/100% #/gameplay.sqlite",
		"//server/share/tavern.sqlite3",
		"/tmp/x?mode=memory&vfs=os#/gameplay.sqlite",
	} {
		db, err := sql.Open("sqlite3", sqliteFileURI(path, "vfs=tavernpath&mode=ro"))
		if err != nil {
			t.Fatal(err)
		}
		_ = db.Ping()
		db.Close()
		if probe.path != path {
			t.Fatalf("SQLite received %q, want %q", probe.path, path)
		}
	}
}
