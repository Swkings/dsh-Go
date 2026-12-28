package tavern

import (
	"bytes"
	"errors"
	"testing"
)

func authorBooksFixture() storyObject {
	doc := authorDraftFixture()
	base := storyJSON([]byte(`{"format":"dshgo-lorebook","version":1,"stWorldName":"private-name",
		"importReport":{"private-report":true},"book":{"name":"Captured","entries":{"a/b~":{"content":"old"}}}}`))
	book := storyObject{
		"target": storyObject{"kind": "lorebook", "id": "world"}, "present": true, "sourceFormat": "dshgo-lorebook",
		"base": base, "rawText": string(encoded(base)), "mediaRefs": []any{},
	}
	doc["sources"] = append(doc["sources"].([]any), book)
	doc["changes"] = storyJSON([]byte(`[
		{"id":"one","physicalResourceId":"lorebook:world","operation":"set","path":"/book/entries/a~1b~0",
			"value":{"content":"replace"},"dependsOn":[]},
		{"id":"two","physicalResourceId":"character:card","operation":"remove","path":"/data/extensions/dshgo","dependsOn":["one"]},
		{"id":"three","physicalResourceId":"lorebook:world","operation":"set","path":"/book/entries/a~1b~0/content",
			"value":"private-final","dependsOn":["two"]}
	]`))
	return doc
}

func TestLegacyAuthorBooks(t *testing.T) {
	source := legacyGroupFixture(t)
	text := string(encoded(authorBooksFixture()))
	fixtureSQL(t, source, `INSERT INTO authoring_drafts VALUES
		('draft-A',3,'`+text+`',1,5000), ('draft-B',3,'`+text+`',1,5000);`)
	lib := &Library{dir: t.TempDir()}
	t.Cleanup(lib.Close)
	m, err := lib.Preview(t.Context(), source)
	if err != nil || m.Drafts != 2 || m.SkippedDrafts != 0 {
		t.Fatal("distinct draft ids were merged", err)
	}
	if err := lib.Confirm(t.Context(), m.ID); err != nil {
		t.Fatal(err)
	}
	card := legacyID("card", "card")
	drafts, err := lib.PackAuthorDrafts(card)
	if err != nil || len(drafts) != 2 || len(drafts[0].Books) != 1 || len(drafts[1].Books) != 1 ||
		drafts[0].HasDefinition || drafts[0].Books[0].Name != "Captured" || bytes.Contains(encoded(drafts), []byte("private-")) {
		t.Fatal("invalid draft projection", err)
	}
	active, foreign := drafts[0].Books[0].ID, drafts[1].Books[0].ID
	req := PackDraftRequest{CardID: card, DraftID: drafts[0].ID, DraftRevision: 3, PackID: "test", PackVersion: "1"}
	if _, err := lib.PreviewPackDraft(req); !errors.Is(err, errPackDraftEmpty) {
		t.Fatal("empty candidate fell back to live data", err)
	}
	for _, ids := range [][]string{{active, active}, {foreign}, {legacyID("book", "world")}, {embeddedBook}, {""}} {
		req.BookIDs = ids
		if _, err := lib.PreviewPackDraft(req); !errors.Is(err, errPackInvalid) {
			t.Fatal("unselected or repeated resource accepted", err)
		}
	}
	req.BookIDs = []string{active}
	preview, err := lib.PreviewPackDraft(req)
	if err != nil || preview.HasDefinition || preview.Resources != 1 || preview.Entries != 1 {
		t.Fatal("draft without dshgo lost its selected book", err)
	}
	raw, err := lib.ExportPackDraft(req, preview.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	pack, err := decodePack(raw)
	_, present := pack.manifest["dshgo"]
	if err != nil || present || len(pack.files) != 2 || string(pack.files["lorebooks/1.json"]) !=
		`{"entries":{"a/b~":{"content":"private-final"}},"name":"Captured"}` {
		t.Fatal("incorrect candidate or exposed local metadata", err)
	}
	dir, _ := lib.directory(card)
	stored, err := readAuthorDraft(dir, card, req.DraftID)
	if err != nil || string(stored.Data) != "{}" || len(stored.Books) != 1 || !bytes.Equal(stored.Books[0], pack.files["lorebooks/1.json"]) {
		t.Fatal("stored unrelated source fields", err)
	}
	req.DraftID, req.BookIDs = drafts[1].ID, []string{foreign}
	if _, err := lib.ExportPackDraft(req, preview.PreviewID); !errors.Is(err, errPackDraftStale) {
		t.Fatal("reused another draft's preview", err)
	}
	if next, err := lib.Preview(t.Context(), source); err != nil || next.Drafts != 0 || next.SkippedDrafts != 2 {
		t.Fatal("repeated migration created duplicates", err)
	}
}

func TestLegacyAuthorBooksRejected(t *testing.T) {
	for path, value := range map[string]any{
		"/sources/1/target/id": "../bad", "/sources/1/sourceFormat": "st-json", "/sources/1/origin": "seed",
		"/sources/1/mediaRefs": []any{"asset"}, "/sources/1/rawText": "{}", "/sources/1/target/kind": "preset",
		"/changes/2/dependsOn": []any{}, "/changes/1/dependsOn": []any{"three"}, "/changes/0/physicalResourceId": "lorebook:absent",
		"/changes/1/path": "/data", "/changes/2/path": "/book/entries", "/changes/2/operation": "remove",
	} {
		doc := authorBooksFixture()
		parts, _ := stateTokens(path)
		if _, issue := statePut(doc, parts, value, false); issue != nil {
			t.Fatal("bad fixture", path)
		}
		if _, draft := legacyAuthorCandidate(string(encoded(doc))); draft.Data != nil {
			t.Error("accepted invalid multi-source draft", path)
		}
	}
	doc := authorBooksFixture()
	sources := doc["sources"].([]any)
	other := storyCopy(sources[0]).(storyObject)
	other["target"].(storyObject)["id"] = "other"
	doc["changes"] = []any{}
	for _, rows := range [][]any{{sources[1]}, {sources[0], other, sources[1]}, {sources[0], sources[1], sources[1]}} {
		doc["sources"] = rows
		if _, draft := legacyAuthorCandidate(string(encoded(doc))); draft.Data != nil {
			t.Error("accepted ambiguous or missing source")
		}
	}
}
