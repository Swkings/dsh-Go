package tavern

import (
	"bytes"
	"errors"
	"fmt"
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
	if err != nil || migration.Cards != 1 || migration.Drafts != 4 || migration.BookDrafts != 2 || migration.SkippedDrafts != 1 {
		t.Fatal("expected two card and two standalone book drafts, skipping regex", err)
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
	checkDartSaveAuthorBook(t, l.dir, result)
	checkDartAuthorPrimaries(t, result)
	checkDartAuthorHistory(t, source, result)
}

func checkDartAuthorHistory(t *testing.T, source, result string) {
	t.Helper()
	for _, multi := range []bool{false, true} {
		l := &Library{dir: t.TempDir()}
		t.Cleanup(l.Close)
		path, count := source, 2
		if multi {
			path, count = result+".multi", 1
		}
		m, err := l.Preview(t.Context(), path)
		if err != nil || m.SelectableDrafts != count {
			t.Fatal("missing selectable Dart revision", m.SelectableDrafts, err)
		}
		if err := l.ConfirmMigrationWithHistory(t.Context(), m.ID, false, true); err != nil {
			t.Fatal(err)
		}
		cards, err := l.Shelf()
		if err != nil {
			t.Fatal(err)
		}
		var card string
		for _, row := range cards {
			if !multi || row.Card.Name == "Second" {
				card = row.Card.ID
			}
		}
		drafts, err := l.PackAuthorDrafts(card)
		if err != nil || len(drafts) != count {
			t.Fatal("missing selectable projections", err)
		}
		for _, draft := range drafts {
			if len(draft.ChangeOptions) != draft.Changes || bytes.Contains(encoded(draft), []byte("private-")) {
				t.Fatal("unsafe or incomplete summary")
			}
			req := PackDraftRequest{CardID: card, DraftID: draft.ID, DraftRevision: draft.Revision, PackID: "saved", PackVersion: "1", SelectChanges: true}
			verify := func(suffix string) {
				t.Helper()
				data, err := os.ReadFile(result + suffix)
				if err != nil {
					t.Fatal(err)
				}
				want, err := decodePack(data)
				if err != nil {
					t.Fatal(err)
				}
				p, err := l.PreviewPackDraft(req)
				if err != nil || p.AppliedChanges == nil || *p.AppliedChanges != len(req.ChangeNumbers) {
					t.Fatal("selection not acknowledged", suffix, err)
				}
				raw, err := l.ExportPackDraft(req, p.PreviewID)
				if err != nil {
					t.Fatal(err)
				}
				got, err := decodePack(raw)
				if err != nil || !stateEqual(got.manifest, want.manifest) || len(got.files) != len(want.files) {
					t.Fatal("selection differs from Dart", suffix, err)
				}
				for name, file := range want.files {
					if name != "pack.json" && !bytes.Equal(got.files[name], file) {
						t.Fatal("book data differs from Dart", suffix)
					}
				}
			}
			switch {
			case multi:
				req.PackID = "multiple"
				req.BookIDs = []string{draft.Books[0].ID}
				req.ChangeNumbers = []int{3}
				if _, err := l.PreviewPackDraft(req); !errors.Is(err, errDraftDependency) {
					t.Fatal("missing other primary dependency accepted")
				}
				req.ChangeNumbers = []int{3, 2}
				verify(".primary.partial")
			case len(draft.Books) > 0:
				req.BookIDs = []string{draft.Books[2].ID, draft.Books[0].ID}
				req.ChangeNumbers = []int{4, 3, 2}
				verify(".books.partial")
			default:
				verify(".base")
				req.SchemaRoots = []string{"/a~1b~0c"}
				req.ChangeNumbers = []int{5, 1}
				verify(".partial")
			}
		}
	}
}

func checkDartAuthorPrimaries(t *testing.T, path string) {
	t.Helper()
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	m, err := l.Preview(t.Context(), path+".multi")
	if err != nil || m.Drafts != 1 || m.BookDrafts != 0 || m.SkippedDrafts != 0 || m.Cards != 3 {
		t.Fatal("multi-character revision", m, err)
	}
	if err = l.Confirm(t.Context(), m.ID); err != nil {
		t.Fatal(err)
	}
	shelf, err := l.Shelf()
	if err != nil {
		t.Fatal(err)
	}
	cards := map[string]string{}
	for _, c := range shelf {
		cards[c.Card.Name] = c.Card.ID
	}
	read := func(file string) []byte {
		t.Helper()
		raw, err := os.ReadFile(path + file)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	for i, name := range []string{"First", "Second"} {
		id := cards[name]
		list, err := l.PackAuthorDrafts(id)
		if err != nil || len(list) != 1 || bytes.Contains(encoded(list), []byte("private-")) {
			t.Fatal("primary summary", name, err)
		}
		d := list[0]
		if !d.Multiple || d.CanSaveCard != (i == 0) || d.Changes != 4 || d.Revision != 2 || len(d.Books) != 1 ||
			len(d.SaveBookIDs) != 1 || d.SaveBookIDs[0] != d.Books[0].ID {
			t.Fatal("missing or unauthorized Save As choice", name)
		}
		req := PackDraftRequest{CardID: id, DraftID: d.ID, DraftRevision: d.Revision, PackID: "multiple", PackVersion: "1", BookIDs: d.SaveBookIDs}
		p, err := l.PreviewPackDraft(req)
		if err != nil || !p.HasDefinition || p.Resources != 1 || p.Entries != 1 {
			t.Fatal("primary preview", err)
		}
		raw, err := l.ExportPackDraft(req, p.PreviewID)
		if err != nil {
			t.Fatal(err)
		}
		want, err := decodePack(read(fmt.Sprintf(".primary.%d", i)))
		if err != nil {
			t.Fatal(err)
		}
		got, err := decodePack(raw)
		if err != nil || !stateEqual(want.manifest, got.manifest) || len(got.files) != 2 ||
			!bytes.Equal(got.files["lorebooks/1.json"], want.files["lorebooks/1.json"]) {
			t.Fatal("export diverged from Dart", name, err)
		}
		copyID, err := l.SaveAuthorCard(id, d.ID, d.Revision)
		if i == 1 {
			if !errors.Is(err, errPackDraftStale) || copyID != "" {
				t.Fatal("Dart refused this dependent Save As", err)
			}
			continue
		}
		if err != nil || copyID == id || copyID == cards["Saved"] {
			t.Fatal("new character identity", err)
		}
		if card, format, err := l.ExportCard(copyID, true); err != nil || format != "json" || !bytes.Equal(card, read(".copy")) {
			t.Fatal("saved JSON differs from Dart", err)
		}
		saved, err := l.SaveCardAuthorBook(id, d.ID, d.Revision, d.Books[0].ID)
		if err != nil || saved.Active || saved.Embedded {
			t.Fatal("standalone book", err)
		}
		if book, err := l.ExportBook("", saved.ID); err != nil || !bytes.Equal(book, read(".local")) {
			t.Fatal("saved book lost its local envelope", err)
		}
	}
}

func checkDartSaveAuthorBook(t *testing.T, dir, result string) {
	t.Helper()
	l := &Library{dir: dir}
	t.Cleanup(l.Close)
	list, err := l.BookAuthorDrafts()
	if err != nil || len(list) != 2 || bytes.Contains(encoded(list), []byte("private-")) {
		t.Fatal("standalone drafts after reopen", err)
	}
	seen := map[string]bool{}
	for _, draft := range list {
		originals := draft.Revision == 1 && draft.Changes == 0 && len(draft.Books) == 2
		repaired := draft.Revision == 2 && draft.Changes == 1 && len(draft.Books) == 1
		if draft.HasDefinition || !(originals || repaired) {
			t.Fatal("unexpected standalone revision")
		}
		for i, book := range draft.Books {
			saved, err := l.SaveAuthorBook(draft.ID, draft.Revision, book.ID)
			if err != nil || saved.Name != book.Name || saved.Active || saved.Embedded || saved.Entries != 1 {
				t.Fatal("failed to save one draft book", err)
			}
			seen[book.Name] = true
			want, err := os.ReadFile(fmt.Sprintf("%s.book.%d.%d", result, len(draft.Books), i))
			if err != nil {
				t.Fatal(err)
			}
			got, err := l.ExportBook("", saved.ID)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatal("Go Save As differs from Dart", book.Name, err)
			}
		}
	}
	if !seen["Raw"] || !seen["Original"] || !seen["Seed"] {
		t.Fatal("missing raw, wrapped or corrected seed")
	}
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
