package tavern

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func libraryPack(t *testing.T, external, version, asset string) []byte {
	t.Helper()
	raw, err := encodePack(storyObject{
		"formatVersion": 1, "packId": external, "packVersion": version, "name": "海港",
		"resources": []any{
			storyObject{"kind": "castCard", "localId": "bell", "path": "crew.json"},
			storyObject{"kind": "opaque", "localId": "cover", "path": "images/cover"},
		},
	}, map[string][]byte{"crew.json": cardFixture(t, "v3.json"), "images/cover": []byte(asset), "hidden": []byte("private")})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestPackLibraryDocuments(t *testing.T) {
	l := &Library{dir: filepath.Join(t.TempDir(), "library")}
	if v, err := l.Packs(false); err != nil || len(v) != 0 {
		t.Fatal(v, err)
	}
	if _, err := l.ExportPack(PackRef{}); !errors.Is(err, errPackMissing) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	raw := libraryPack(t, "港", "1", "data")
	if _, err := l.ImportPack(ctx, raw); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(l.dir); !os.IsNotExist(err) {
		t.Fatal("unexpected changes", err)
	}
	receipt, err := l.ImportPack(t.Context(), raw)
	if err != nil || receipt.Reused || receipt.Version.Name != "海港" || len(receipt.Version.Resources) != 2 {
		t.Fatal(err)
	}
	ref := receipt.Version.Ref
	if cards, err := l.Shelf(); err != nil || len(cards) != 0 {
		t.Fatal("implicit character", err)
	}
	for _, id := range []string{"hidden", "images/cover", "../crew.json", "pack.json"} {
		if _, _, err := l.PackResource(ref, id); !errors.Is(err, errPackMissing) {
			t.Fatal(id, err)
		}
	}
	if data, ext, err := l.PackResource(ref, "cover"); err != nil || ext != "bin" || string(data) != "data" {
		t.Fatal(ext, err)
	}
	if data, ext, err := l.PackResource(ref, "bell"); err != nil || ext != "json" || !bytes.Equal(data, cardFixture(t, "v3.json")) {
		t.Fatal(ext, err)
	}
	if _, err := l.ImportPack(t.Context(), libraryPack(t, "港", "1", "different")); !errors.Is(err, errPackConflict) {
		t.Fatal(err)
	}
	if _, err := l.RemovePack(ref, receipt.Version.Availability, "op1"); err != nil {
		t.Fatal(err)
	}
	restart := &Library{dir: l.dir}
	reused, err := restart.ImportPack(t.Context(), raw)
	if err != nil || !reused.Reused || !reused.Version.Removed || reused.Version.Ref != ref {
		t.Fatal("tombstone lost", err)
	}
	if versions, err := restart.Packs(false); err != nil || len(versions) != 0 {
		t.Fatal(err)
	}
	if versions, err := restart.Packs(true); err != nil || len(versions) != 1 || versions[0].Name != "海港" {
		t.Fatal(err)
	}
	if exported, err := restart.ExportPack(ref); err != nil || !bytes.Equal(raw, exported) {
		t.Fatal("archive changed", err)
	}
}
