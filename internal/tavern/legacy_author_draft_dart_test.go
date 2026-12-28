package tavern

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDartTavernAuthorDraft(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	dir := t.TempDir()
	source, result := filepath.Join(dir, "source"), filepath.Join(dir, "saved.dshpack")
	cmd := exec.CommandContext(t.Context(), "dart", "run", "tool/wails_author_draft.dart", source, result)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "DART_SUPPRESS_ANALYTICS=true")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Dart author draft: %v\n%s", err, output)
	}
	raw, err := os.ReadFile(result)
	if err != nil {
		t.Fatal(err)
	}
	want, err := decodePack(raw)
	if err != nil || !stateEqual(want.manifest["schemaPatches"], storyJSON([]byte(`[{"path":"/a~1b~0c","node":{"type":"integer","maximum":9}}]`))) {
		t.Fatal("Dart did not materialize the dependent edit", err)
	}
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	migration, err := l.Preview(t.Context(), source)
	if err != nil || migration.Cards != 1 || migration.Drafts != 1 || migration.SkippedDrafts != 1 {
		t.Fatal("expected one single-character draft and one unsupported draft", err)
	}
	if err = l.Confirm(t.Context(), migration.ID); err != nil {
		t.Fatal(err)
	}
	shelf, err := l.Shelf()
	if err != nil || len(shelf) != 1 || shelf[0].Card.Name != "private-original" {
		t.Fatal("migration changed the live character", err)
	}
	card := shelf[0].Card.ID
	drafts, err := l.PackAuthorDrafts(card)
	if err != nil || len(drafts) != 1 || drafts[0].Revision != 2 || drafts[0].Changes != 5 || drafts[0].UpdatedAt <= 0 {
		t.Fatal("lost the saved revision", err)
	}
	req := PackDraftRequest{CardID: card, PackID: "saved", PackVersion: "1", SchemaRoots: []string{"/a~1b~0c"}}
	if _, err = l.PreviewPackDraft(req); !errors.Is(err, errPackDraftSchema) {
		t.Fatal("draft-only schema appeared on the live card", err)
	}
	req.DraftID, req.DraftRevision = drafts[0].ID, drafts[0].Revision
	preview, err := l.PreviewPackDraft(req)
	if err != nil || !preview.HasDefinition || preview.Resources != 0 || preview.PreviewID == "" {
		t.Fatal("saved candidate was not previewed", err)
	}
	summary := encoded([]any{migration, drafts, preview})
	for _, private := range []string{"private-", "a~1b~0c", "9007199254740993", "authorityRevision", "rawText"} {
		if bytes.Contains(summary, []byte(private)) {
			t.Fatal("saved source escaped into a summary")
		}
	}
	archive, err := l.ExportPackDraft(req, preview.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodePack(archive)
	if err != nil || len(got.files) != 1 || !stateEqual(got.manifest, want.manifest) ||
		!bytes.Contains([]byte(got.manifestRaw), []byte("9007199254740993")) || bytes.Contains([]byte(got.manifestRaw), []byte("private-")) {
		t.Fatal("Go export diverged from the saved Dart candidate", err)
	}
}
