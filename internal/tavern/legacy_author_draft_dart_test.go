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
	if err != nil || migration.Cards != 1 || migration.Drafts != 2 || migration.SkippedDrafts != 2 {
		t.Fatal("expected two card drafts, skipping regex and book-only drafts", err)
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
	if err != nil || len(drafts) != 2 || drafts[0].ID == drafts[1].ID {
		t.Fatal("lost a draft with the same card and revision", err)
	}
	for _, draft := range drafts {
		if draft.Revision != 2 || draft.Changes != 5 || draft.UpdatedAt <= 0 || !draft.HasDefinition {
			t.Fatal("lost the saved revision")
		}
	}
	single, multi := drafts[0], drafts[1]
	if len(single.Books) != 0 {
		single, multi = multi, single
	}
	req := PackDraftRequest{CardID: card, PackID: "saved", PackVersion: "1", SchemaRoots: []string{"/a~1b~0c"}}
	if _, err = l.PreviewPackDraft(req); !errors.Is(err, errPackDraftSchema) {
		t.Fatal("draft-only schema appeared on the live card", err)
	}
	req.DraftID, req.DraftRevision = single.ID, single.Revision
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
	checkDartAuthorBooks(t, l, card, multi, result+".books")
}

func checkDartAuthorBooks(t *testing.T, l *Library, card string, draft PackAuthorDraft, path string) {
	t.Helper()
	books := draft.Books
	if len(books) != 3 || books[0].Name != "Raw" || books[1].Name != "Excluded" || books[2].Name != "Revised" {
		t.Fatal("lost candidate names or source order")
	}
	for _, b := range books {
		if b.Entries != 1 || b.Active || b.Embedded || !idPattern.MatchString(b.ID) {
			t.Fatal("unexpected draft book projection")
		}
	}
	req := PackDraftRequest{CardID: card, PackID: "saved", PackVersion: "1", DraftID: draft.ID, DraftRevision: draft.Revision,
		BookIDs: []string{books[2].ID, books[0].ID}}
	preview, err := l.PreviewPackDraft(req)
	if err != nil || !preview.HasDefinition || preview.Resources != 2 || preview.Entries != 2 || bytes.Contains(encoded(preview), []byte("private-")) {
		t.Fatal("unexpected multi-source projection", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want, err := decodePack(raw)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := l.ExportPackDraft(req, preview.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodePack(archive)
	if err != nil || len(got.files) != 3 || !stateEqual(got.manifest, want.manifest) {
		t.Fatal("draft declaration or entry mapping differs from Dart", err)
	}
	for _, key := range []string{"lorebooks/1.json", "lorebooks/2.json"} {
		if !bytes.Equal(got.files[key], want.files[key]) {
			t.Fatal("selected resource differs from Dart", key)
		}
	}
	if !bytes.HasPrefix(got.files["lorebooks/1.json"], []byte("\uFEFF")) ||
		!bytes.Contains(got.files["lorebooks/2.json"], []byte("private-revised")) ||
		!bytes.Contains(got.files["lorebooks/2.json"], []byte("9007199254740993")) {
		t.Fatal("expected unchanged raw text and dependent edits")
	}
}
