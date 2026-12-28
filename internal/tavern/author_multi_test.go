package tavern

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func multiAuthorFixture() storyObject {
	doc := authorDraftFixture()
	actor := storyCopy(doc["sources"].([]any)[0]).(storyObject)
	actor["target"].(storyObject)["id"] = "actor"
	raw := "\uFEFF" + `{"spec":"chara_card_v3","spec_version":"3.0","data":{"name":"Sibling","description":"private-other"}}`
	actor["base"], actor["rawText"] = authorObject(raw), raw
	doc["sources"] = append(doc["sources"].([]any), actor)
	return doc
}

func TestLegacyAuthorMultipleOwners(t *testing.T) {
	source := legacyGroupFixture(t)
	doc, world := multiAuthorFixture(), standaloneDraftFixture()
	doc["sources"] = append(doc["sources"].([]any), world["sources"].([]any)[0])
	change := world["changes"].([]any)[0].(storyObject)
	change["dependsOn"] = []any{"schema"}
	doc["changes"] = append(doc["changes"].([]any), change)
	fixtureSQL(t, source, `INSERT INTO authoring_drafts VALUES ('multi',3,'`+string(encoded(doc))+`',1,4000);`)
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	m, err := l.Preview(t.Context(), source)
	if err != nil || m.Drafts != 1 || m.BookDrafts != 0 || m.SkippedDrafts != 0 {
		t.Fatal("expected one saved revision", m, err)
	}
	if err := l.Confirm(t.Context(), m.ID); err != nil {
		t.Fatal(err)
	}
	card, actor := legacyID("card", "card"), legacyID("card", "actor")
	get := func(owner string) PackAuthorDraft {
		t.Helper()
		rows, err := l.PackAuthorDrafts(owner)
		if err != nil || len(rows) != 1 || !rows[0].Multiple || !rows[0].CanSaveCard || len(rows[0].Books) != 1 ||
			len(rows[0].SaveBookIDs) != 0 || bytes.Contains(encoded(rows), []byte("private-")) {
			t.Fatal("invalid multi-character summary", err)
		}
		return rows[0]
	}
	first, second := get(card), get(actor)
	if first.ID == second.ID || !first.HasDefinition || second.HasDefinition || first.Books[0].ID == second.Books[0].ID {
		t.Fatal("primary identity or declarations crossed")
	}
	if only, err := l.BookAuthorDrafts(); err != nil || len(only) != 0 {
		t.Fatal("shared book became a standalone authoring draft", err)
	}
	if _, err = l.SaveAuthorCard(card, second.ID, second.Revision); !errors.Is(err, errPackDraftStale) {
		t.Fatal("accepted another primary", err)
	}
	if _, err = l.SaveAuthorCard(actor, second.ID, second.Revision+1); !errors.Is(err, errPackDraftStale) {
		t.Fatal("accepted another revision", err)
	}
	if _, err = l.SaveCardAuthorBook(actor, second.ID, second.Revision, second.Books[0].ID); !errors.Is(err, errPackDraftStale) {
		t.Fatal("book depends on a character change", err)
	}
	req := PackDraftRequest{CardID: actor, DraftID: second.ID, DraftRevision: second.Revision, PackID: "packs", PackVersion: "1",
		BookIDs: []string{first.Books[0].ID}}
	if _, err := l.PreviewPackDraft(req); !errors.Is(err, errPackInvalid) {
		t.Fatal("borrowed another primary's book", err)
	}
	req.BookIDs = []string{second.Books[0].ID}
	preview, err := l.PreviewPackDraft(req)
	if err != nil || preview.HasDefinition || preview.Resources != 1 {
		t.Fatal("resource-only export", err)
	}
	fresh, err := l.SaveAuthorCard(actor, second.ID, second.Revision)
	if err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(filepath.Join(l.dir, fresh))
	if err != nil || len(files) != 1 || files[0].Name() != "card" {
		t.Fatal("unexpected media, history or grants", err)
	}
	want := doc["sources"].([]any)[1].(storyObject)["rawText"]
	if raw, _, err := l.ExportCard(fresh, true); err != nil || string(raw) != want {
		t.Fatal("unchanged source lost its original bytes", err)
	}
	if again, err := l.Preview(t.Context(), source); err != nil || again.Drafts != 0 || again.SkippedDrafts != 1 {
		t.Fatal("repeat imported projections as separate drafts", err)
	}
	sets, err := filepath.Glob(filepath.Join(l.dir, "lorebooks", "*.bookset"))
	if err != nil || len(sets) != 1 {
		t.Fatal("duplicated shared books", err)
	}
	fixtureFile(t, sets[0], []byte(`[]`))
	if _, err = l.ExportPackDraft(req, preview.PreviewID); !errors.Is(err, errPackDraftStale) {
		t.Fatal("exported changed sources", err)
	}
	if _, err = l.SaveAuthorCard(card, first.ID, first.Revision); !errors.Is(err, errPackDraftStale) {
		t.Fatal("saved from a damaged revision", err)
	}
}

func TestLegacyAuthorMultipleSaveAsEligibility(t *testing.T) {
	doc := multiAuthorFixture()
	rows, _ := legacyAuthorCandidates(string(encoded(doc)))
	if len(rows) != 2 || len(rows[1].file.Candidate) == 0 || string(rows[1].file.Data) != "{}" {
		t.Fatal("card without a declaration or books should still support Save As")
	}
	doc["changes"] = append(doc["changes"].([]any), storyObject{
		"id": "foreign", "physicalResourceId": "character:actor", "operation": "set", "path": "/data/extensions",
		"value": storyObject{"dshgo": storyObject{"v": 1}, "CanSaveCard": true}, "dependsOn": []any{"rename"},
	})
	rows, _ = legacyAuthorCandidates(string(encoded(doc)))
	if len(rows) != 2 || rows[1].file.Candidate != nil || bytes.Contains(rows[1].file.Data, []byte("CanSaveCard")) {
		t.Fatal("body fields granted Save As or leaked unrelated fields")
	}
}
