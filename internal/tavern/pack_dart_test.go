package tavern

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type dartPackSnapshot struct {
	Ref                                 PackRef
	Availability                        PackRevision
	Removed                             bool
	ExternalPackID, Digest, ManifestRaw string
	Inspection                          storyObject
	Archive                             []byte
	Resources                           map[string][]byte
}

func dartPackCatalog(t *testing.T, root, db string, archives ...[]byte) []dartPackSnapshot {
	t.Helper()
	args := []string{"run", "tool/wails_packs.dart", db, db + ".json"}
	for i, raw := range archives {
		name := fmt.Sprintf("%s-%d.dshpack", db, i)
		if err := os.WriteFile(name, raw, 0600); err != nil {
			t.Fatal(err)
		}
		args = append(args, name)
	}
	cmd := exec.CommandContext(t.Context(), "dart", args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "DART_SUPPRESS_ANALYTICS=true")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Dart pack catalog: %v\n%s", err, output)
	}
	raw, err := os.ReadFile(db + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var snapshots []dartPackSnapshot
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&snapshots); err != nil {
		t.Fatal(err)
	}
	return snapshots
}

// Migration retains historical diagnostics and tombstones. Portable archives
// carry only the immutable content, so a fresh Dart catalog starts active.
func TestDartTavernPacks(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	seed := dartPackCatalog(t, root, source)
	if len(seed) != 2 || !seed[0].Removed || seed[1].Removed || seed[0].Availability.Revision != 2 ||
		seed[1].Availability.Revision != 1 || seed[0].Ref.InstalledPackID != seed[1].Ref.InstalledPackID {
		t.Fatal("expected two Dart versions and one removal")
	}
	l := &Library{dir: filepath.Join(dir, "go")}
	t.Cleanup(l.Close)
	preview, err := l.Preview(t.Context(), source)
	if err != nil || preview.Packs != 2 || preview.Cards != 0 {
		t.Fatal("pack-only preview", preview.Packs, preview.Cards, err)
	}
	if rows, err := l.Packs(true); err != nil || len(rows) != 0 {
		t.Fatal("preview changed the catalog", err)
	}
	if err := l.Confirm(t.Context(), preview.ID); err != nil {
		t.Fatal(err)
	}
	all, err := l.Packs(true)
	if err != nil || len(all) != 2 {
		t.Fatal("migrated versions", len(all), err)
	}
	if active, err := l.Packs(false); err != nil || len(active) != 1 || active[0].Ref != seed[1].Ref {
		t.Fatal("tombstone visibility", err)
	}
	var exports [][]byte
	for i, v := range all {
		want := seed[i]
		if v.Ref != want.Ref || v.ExternalPackID != want.ExternalPackID || v.ExternalPackID != "\uFEFF群岛" ||
			v.Digest != want.Digest || v.Removed != want.Removed || v.Availability.Revision != want.Availability.Revision ||
			v.Availability.DomainID == "" || v.Availability.DomainID == want.Availability.DomainID ||
			v.Availability.DomainID != all[0].Availability.DomainID {
			t.Fatalf("version %d lost its identity, availability or fresh revision domain", i)
		}
		if v.ManifestRaw != want.ManifestRaw || !strings.HasPrefix(v.ManifestRaw, "\uFEFF") ||
			!stateEqual(v.Manifest["foreign"], []any{json.Number("9007199254740993"), nil}) ||
			!stateEqual(v.Inspection, want.Inspection) {
			t.Fatalf("version %d changed the manifest or re-inspected saved diagnostics", i)
		}
		checkPackDiagnostics(t, v)
		for id, data := range want.Resources {
			ext := "json"
			if id == "asset" {
				ext = "bin"
			}
			got, suffix, err := l.PackResource(v.Ref, id)
			if err != nil || suffix != ext || !bytes.Equal(got, data) {
				t.Fatalf("version %d resource %q: %v", i, id, err)
			}
		}
		if _, _, err := l.PackResource(v.Ref, "unlisted.bin"); err != errPackMissing {
			t.Fatal("undeclared resource exposed", err)
		}
		raw, err := l.ExportPack(v.Ref)
		if err != nil || !bytes.Equal(raw, want.Archive) {
			t.Fatal("original Dart archive changed", err)
		}
		exports = append(exports, raw)
		replay, err := l.ImportPack(t.Context(), raw)
		if err != nil || !replay.Reused || replay.Version.Removed != v.Removed ||
			replay.Version.Availability != v.Availability || !stateEqual(replay.Version.Inspection, v.Inspection) {
			t.Fatal("reimport changed a migrated version", err)
		}
	}

	p, err := decodePack(exports[1])
	if err != nil {
		t.Fatal(err)
	}
	delete(p.files, packRoot)
	p.manifest["packVersion"] = "Go"
	fresh, err := encodePack(p.manifest, p.files)
	if err != nil {
		t.Fatal(err)
	}
	created, err := l.ImportPack(t.Context(), fresh)
	if err != nil || created.Reused || created.Version.Ref.InstalledPackID != all[0].Ref.InstalledPackID {
		t.Fatal("Go version was not added to the existing pack", err)
	}
	checkPackDiagnostics(t, created.Version)
	if shelf, err := l.Shelf(); err != nil || len(shelf) != 0 {
		t.Fatal("cast became a live character", err)
	}
	exports = append(exports, fresh)
	all = append(all, created.Version)
	reopened := dartPackCatalog(t, root, filepath.Join(dir, "reopened"), exports...)
	if len(reopened) != len(all) {
		t.Fatal("Dart could not read every original and new version")
	}
	for i, row := range reopened {
		v := all[i]
		// The new version reuses the second version's files. Dart's fixed
		// inspection clock also makes its complete per-resource report comparable.
		want := seed[min(i, 1)]
		if row.Removed || row.ExternalPackID != v.ExternalPackID || row.Ref.PackVersion != v.Ref.PackVersion ||
			row.Digest != v.Digest || !stateEqual(row.Inspection, want.Inspection) ||
			row.ManifestRaw != v.ManifestRaw || !bytes.Equal(row.Archive, exports[i]) ||
			!maps.EqualFunc(row.Resources, want.Resources, bytes.Equal) {
			t.Fatalf("Dart re-import changed version %d", i)
		}
	}
}

func checkPackDiagnostics(t *testing.T, v PackVersion) {
	t.Helper()
	if len(v.Resources) != 3 || v.Resources[0].LocalID != "\uFEFFrules" || v.Resources[0].Entries != 1 ||
		!slices.Contains(v.Resources[0].Issues, "invalid-rule") || !slices.Contains(v.Resources[0].Issues, "invalid-script") {
		t.Fatal("missing source-indexed regex diagnostics")
	}
}
