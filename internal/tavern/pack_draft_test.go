package tavern

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPackDraftPreviewAndExport(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	card, err := l.Import([]byte(`{"spec":"chara_card_v3","spec_version":"3.0","data":{"name":"draft","first_mes":"private greeting","character_book":{"entries":[{"content":"private embedded"}]},"extensions":{"other":"private extension","dshgo":{"v":1,"state":{"schema":{"type":"object","properties":{"score":{"type":"integer"}}}},"director":{"secretSlots":{"example":"private slot"}},"future":9007199254740993}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if books, err := l.PackDraftSources(card.ID); err != nil || len(books) != 0 {
		t.Fatal("included embedded book", err)
	}
	first := []byte(`{"name":"harbor","entries":{"a/b":{"content":"selected content","keys":["boat"]}}}`)
	id, err := l.ImportBook(first)
	if err != nil {
		t.Fatal(err)
	}
	other, err := l.ImportBook([]byte(`{"name":"other","entries":{"0":{"content":"private unselected"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	books, err := l.PackDraftSources(card.ID)
	if err != nil || len(books) != 2 || bytes.Contains(encoded(books), []byte("content")) {
		t.Fatal("unexpected inventory", err)
	}
	req := PackDraftRequest{CardID: card.ID, PackID: "demo", PackVersion: "1", BookIDs: []string{id}}
	preview, err := l.PreviewPackDraft(req)
	if err != nil || preview.PreviewID == "" || preview.Resources != 1 || preview.Entries != 1 || !preview.HasDefinition ||
		!slices.Contains(preview.Issues, "schema_roots_required") || !slices.Contains(preview.Issues, "director_protected") {
		t.Fatal("incomplete summary", preview, err)
	}
	for _, secret := range []string{"private", "selected content", "example", "future", card.ID, id, other} {
		if bytes.Contains(encoded(preview), []byte(secret)) {
			t.Fatal("source escaped into preview")
		}
	}
	if _, err = l.ExportPackDraft(req, ""); !errors.Is(err, errPackDraftStale) {
		t.Fatal(err)
	}
	req.SchemaRoots = []string{"/score"}
	if _, err = l.ExportPackDraft(req, preview.PreviewID); !errors.Is(err, errPackDraftStale) {
		t.Fatal("changed roots", err)
	}
	preview, err = l.PreviewPackDraft(req)
	if err != nil || slices.Contains(preview.Issues, "schema_roots_required") {
		t.Fatal(err)
	}
	archive, err := l.ExportPackDraft(req, preview.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := decodePack(archive)
	if err != nil || len(p.files) != 2 || !bytes.Equal(p.files["lorebooks/1.json"], first) || !bytes.Contains([]byte(p.manifestRaw), []byte("9007199254740993")) {
		t.Fatal("unexpected contents", err)
	}
	for _, private := range []string{"private greeting", "private embedded", "private extension", "private unselected", card.ID, id, other} {
		if bytes.Contains([]byte(p.manifestRaw), []byte(private)) {
			t.Fatal("unselected data in manifest")
		}
	}
	if rows, err := l.Packs(true); err != nil || len(rows) != 0 {
		t.Fatal("export installed pack", err)
	}
	if _, err := l.ImportPack(t.Context(), archive); err != nil {
		t.Fatal(err)
	}
	changed := req
	changed.BookIDs = []string{other}
	if _, err = l.ExportPackDraft(changed, preview.PreviewID); !errors.Is(err, errPackDraftStale) {
		t.Fatal("selection changed", err)
	}
	base, err := l.root()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "lorebooks", id+".json"), append(first, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = l.ExportPackDraft(req, preview.PreviewID); !errors.Is(err, errPackDraftStale) {
		t.Fatal("book changed", err)
	}
	preview, err = l.PreviewPackDraft(req)
	if err != nil {
		t.Fatal(err)
	}
	card.Name = "changed"
	if err = l.UpdateCard(card); err != nil {
		t.Fatal(err)
	}
	if _, err = l.ExportPackDraft(req, preview.PreviewID); !errors.Is(err, errPackDraftStale) {
		t.Fatal("card changed outside declaration", err)
	}
}

func TestPackDraftSelections(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	c, err := l.Import([]byte(sheet))
	if err != nil {
		t.Fatal(err)
	}
	req := PackDraftRequest{CardID: c.ID, PackID: "map", PackVersion: "1"}
	if _, err = l.PreviewPackDraft(req); !errors.Is(err, errPackDraftEmpty) {
		t.Fatal(err)
	}
	id, err := l.ImportBook([]byte(`{"name":"one","entries":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{{"card"}, {id, id}, {"../book"}} {
		req.BookIDs = bad
		if _, err = l.PreviewPackDraft(req); !errors.Is(err, errPackInvalid) {
			t.Fatal(err)
		}
	}
	req.BookIDs = []string{id}
	preview, err := l.PreviewPackDraft(req)
	if err != nil || preview.HasDefinition || preview.Resources != 1 {
		t.Fatal("standalone book", err)
	}
	req.PackVersion = " "
	if _, err = l.PreviewPackDraft(req); !errors.Is(err, errPackInvalid) {
		t.Fatal(err)
	}
}
