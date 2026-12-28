package tavern

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// First import the original library, so both project the very same binding
// and must agree on fresh local identities as well as the execution fields.
func TestDartTavernPackCardExport(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "dart", append([]string{"run", "tool/wails_export_card.dart"}, args...)...)
		cmd.Dir = root
		if err := cmd.Run(); err != nil {
			t.Fatal("Dart card import/export failed", err)
		}
	}
	write := func(name string, raw []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	_, picture := draftMediaFixture(t, exportRuleHost)
	source := filepath.Join(dir, "source")
	wantFile := filepath.Join(dir, "dart.json")
	run(source, write("host.json", []byte(exportRuleHost)), write("scene.dshpack", exportRulesFixture(t, picture)), wantFile)
	wantRaw, err := os.ReadFile(wantFile)
	if err != nil {
		t.Fatal(err)
	}
	l := &Library{dir: filepath.Join(dir, "migrated")}
	t.Cleanup(l.Close)
	m, err := l.Preview(t.Context(), source)
	if err != nil || m.Cards != 1 || m.EnabledBindings != 1 {
		t.Fatal("missing Dart source", err)
	}
	if err := l.ConfirmMigration(t.Context(), m.ID, true); err != nil {
		t.Fatal(err)
	}
	cards, err := l.Shelf()
	if err != nil || len(cards) != 1 {
		t.Fatal("expected the source card", err)
	}
	req := exportSelection(t, l, cards[0].Card.ID, "")
	preview, err := l.PreviewPackCard(req)
	if err != nil || preview.Images != 1 || preview.Entries != 1 || preview.Regexes != 1 {
		t.Fatal("incorrect merged preview", err)
	}
	raw, err := l.ExportPackCard(req, preview.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	want, got := authorObject(string(wantRaw)), authorObject(string(raw))
	// Unlike the original, omit its side archive of unselected manifests
	// and machine-local metadata. Everything else must be interchangeable.
	delete(want, "dshgo_export_sources")
	delete(want["data"].(storyObject), "modification_date")
	delete(got["data"].(storyObject), "modification_date")
	if !bytes.Equal(encoded(want), encoded(got)) {
		t.Fatal("standalone card differs from the Dart projection")
	}
	run(filepath.Join(dir, "fresh"), write("standalone.json", raw))
}
