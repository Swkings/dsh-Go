package tavern

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func authorDraftFixture() storyObject {
	doc := storyJSON([]byte(`{"version":1,"sources":[{
		"target":{"kind":"character","id":"card"},"present":true,"sourceFormat":"json",
		"authorityRevision":{"domainId":"private-authority","revision":18},
		"mediaRefs":["private-asset"],
		"base":{"spec":"chara_card_v3","spec_version":"3.0","data":{"name":"private-name",
			"extensions":{"other":"private-extension","dshgo":{"v":1,"old":"private-old","~":[0]}}}}
	}],"changes":[
		{"id":"schema","physicalResourceId":"character:card","operation":"set","path":"/data/extensions/dshgo/state","dependsOn":[],
			"value":{"schema":{"type":"object","properties":{}}}},
		{"id":"property","physicalResourceId":"character:card","operation":"set","path":"/data/extensions/dshgo/state/schema/properties/a~1b","dependsOn":["schema"],
			"value":{"type":"integer"}},
		{"id":"rename","physicalResourceId":"character:card","operation":"set","path":"/data/name","value":"private-renamed","dependsOn":["property"]},
		{"id":"maximum","physicalResourceId":"character:card","operation":"set","path":"/data/extensions/dshgo/state/schema/properties/a~1b/maximum",
			"value":9,"dependsOn":["rename"]},
		{"id":"array","physicalResourceId":"character:card","operation":"set","path":"/data/extensions/dshgo/~0/0","value":9007199254740993,"dependsOn":[]},
		{"id":"delete","physicalResourceId":"character:card","operation":"remove","path":"/data/extensions/dshgo/old","value":null,"dependsOn":[]}
	]}`)).(storyObject)
	s := legacyConfigRows(doc["sources"])[0]
	s["rawText"] = "\uFEFF" + string(encoded(s["base"]))
	s["identityText"] = `{"version":1,"sourceFormat":"json","resources":["private-asset"]}`
	return doc
}

func TestLegacyAuthorDraft(t *testing.T) {
	source := legacyGroupFixture(t)
	valid := string(encoded(authorDraftFixture()))
	fixtureSQL(t, source, `INSERT INTO authoring_drafts VALUES
		('private-draft',4,'`+valid+`',1,3000), ('bad',2,'{}',1,4000);`)
	before, err := snapshotDigest(source)
	if err != nil {
		t.Fatal(err)
	}
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	first, err := l.Preview(t.Context(), source)
	if err != nil || first.Drafts != 1 || first.SkippedDrafts != 1 {
		t.Fatal("migration selection", first, err)
	}
	if err = l.Confirm(t.Context(), first.ID); err != nil {
		t.Fatal(err)
	}
	if after, err := snapshotDigest(source); err != nil || before != after {
		t.Fatal("source changed", err)
	}
	card := legacyID("card", "card")
	drafts, err := l.PackAuthorDrafts(card)
	if err != nil || len(drafts) != 1 || !idPattern.MatchString(drafts[0].ID) || !drafts[0].HasDefinition || len(drafts[0].Books) != 0 ||
		drafts[0].Revision != 4 || drafts[0].Changes != 6 || drafts[0].UpdatedAt != 3000 {
		t.Fatal("draft summary", err)
	}
	req := PackDraftRequest{CardID: card, DraftID: drafts[0].ID, DraftRevision: 4, PackID: "example", PackVersion: "1"}
	preview, err := l.PreviewPackDraft(req)
	if err != nil || !preview.HasDefinition || preview.Resources != 0 || !slices.Contains(preview.Issues, "schema_roots_required") {
		t.Fatal("candidate preview", err)
	}
	for _, forbidden := range []string{"private-", "maximum", "9007199254740993", "a/b", "authorityRevision"} {
		if bytes.Contains(encoded([]any{first, drafts, preview}), []byte(forbidden)) {
			t.Fatal("private data in projection")
		}
	}
	req.SchemaRoots = []string{"/a~1b"}
	preview, err = l.PreviewPackDraft(req)
	if err != nil || slices.Contains(preview.Issues, "schema_roots_required") {
		t.Fatal("missing candidate schema", err)
	}
	dir, _ := l.directory(card)
	fixtureFile(t, filepath.Join(dir, "card.json"), []byte(`{"name":"edited","extensions":{"dshgo":{"v":1,"private-current":true}}}`))
	archive, err := l.ExportPackDraft(req, preview.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	pack, err := decodePack(archive)
	want := storyJSON([]byte(`{"v":1,"~":[9007199254740993],"state":{"schema":{"type":"object","properties":{"a/b":{"type":"integer","maximum":9}}}}}`))
	patches := storyJSON([]byte(`[{"path":"/a~1b","node":{"type":"integer","maximum":9}}]`))
	if err != nil || !stateEqual(pack.manifest["dshgo"], want) || !stateEqual(pack.manifest["schemaPatches"], patches) ||
		!bytes.Contains([]byte(pack.manifestRaw), []byte("9007199254740993")) || bytes.Contains([]byte(pack.manifestRaw), []byte("private-")) {
		t.Fatal("candidate lost, changed or leaked", err)
	}
	repeated, err := l.Preview(t.Context(), source)
	if err != nil || repeated.Drafts != 0 || repeated.SkippedDrafts != 2 {
		t.Fatal("duplicate draft", repeated, err)
	}
	fixtureSQL(t, source, "UPDATE authoring_drafts SET revision=5,updated_at=5000 WHERE revision=4")
	next, err := l.Preview(t.Context(), zipFixtureVersion(t, source, false, 17))
	if err != nil || next.Cards != 0 || next.Drafts != 1 || next.SkippedDrafts != 1 {
		t.Fatal("draft-only migration", next, err)
	}
	if err = l.Confirm(t.Context(), next.ID); err != nil {
		t.Fatal(err)
	}
	list, err := l.PackAuthorDrafts(card)
	if err != nil || len(list) != 2 || list[0].Revision != 5 || !reflect.DeepEqual(list[1], drafts[0]) {
		t.Fatal("immutable drafts", err)
	}
	other := req
	other.DraftID, other.DraftRevision = list[0].ID, list[0].Revision
	if _, err = l.ExportPackDraft(other, preview.PreviewID); !errors.Is(err, errPackDraftStale) {
		t.Fatal("reused preview", err)
	}
	path := filepath.Join(dir, req.DraftID+".draft")
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("private-")) || bytes.Contains(raw, []byte(`"Books"`)) {
		t.Fatal("unexpected single-card storage format", err)
	}
	actor := legacyID("card", "actor")
	actorDir, _ := l.directory(actor)
	fixtureFile(t, filepath.Join(actorDir, filepath.Base(path)), raw)
	for _, invalid := range []PackDraftRequest{
		{CardID: card, DraftID: req.DraftID}, {CardID: card, DraftRevision: 4},
		{CardID: actor, DraftID: req.DraftID, DraftRevision: 4}, {CardID: card, DraftID: req.DraftID, DraftRevision: 5},
	} {
		invalid.PackID, invalid.PackVersion = "example", "1"
		if _, err := l.PreviewPackDraft(invalid); !errors.Is(err, errPackDraftStale) {
			t.Fatal("invalid selection", err)
		}
	}
	other.BookIDs = []string{legacyID("book", "world")}
	if _, err = l.PreviewPackDraft(other); !errors.Is(err, errPackInvalid) {
		t.Fatal("foreign book accepted", err)
	}
	fixtureFile(t, path, append(raw, ' '))
	if _, err = l.ExportPackDraft(req, preview.PreviewID); !errors.Is(err, errPackDraftStale) {
		t.Fatal("draft changed after preview", err)
	}
}

func TestLegacyAuthorDraftSingleCardStorage(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	card, err := l.Import([]byte(`{"name":"Current","description":"test","first_mes":"hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	dir, _ := l.directory(card.ID)
	// The previous single-source projection had no Books or HasDefinition.
	raw := []byte(`{"Revision":2,"Changes":0,"UpdatedAt":100,"Source":[1,2,3],"Data":{"extensions":{"dshgo":null}}}`)
	id := authorDraftID(card.ID, raw)
	fixtureFile(t, filepath.Join(dir, id+".draft"), raw)
	list, err := l.PackAuthorDrafts(card.ID)
	if err != nil || len(list) != 1 || !list[0].HasDefinition || len(list[0].Books) != 0 {
		t.Fatal("old explicit null declaration treated as missing", err)
	}
	req := PackDraftRequest{CardID: card.ID, DraftID: id, DraftRevision: 2, PackID: "old", PackVersion: "1"}
	preview, err := l.PreviewPackDraft(req)
	if err != nil || !preview.HasDefinition || preview.Resources != 0 {
		t.Fatal("old declaration unavailable for export", err)
	}
}

func TestLegacyAuthorDraftRejected(t *testing.T) {
	for path, value := range map[string]any{
		"/version": 2, "/sources/0/target/kind": "lorebook", "/sources/0/origin": "seed",
		"/sources/0/rawText": "{}", "/sources/0/identityText": nil, "/sources/0/mediaRefs": []any{},
		"/sources/0/authorityRevision/revision": 0, "/sources/0/present": false,
		"/changes/1/id": "schema", "/changes/0/dependsOn": []any{"property"},
		"/changes/3/dependsOn": []any{"schema"}, "/changes/4/physicalResourceId": "character:actor",
		"/changes/4/path": "/data/extensions/dshgo/~0/1", "/changes/2/path": "/data/missing/name",
		"/changes/5/path": "/data/extensions/dshgo/~0/0", "/changes/5/value": "bad",
		"/changes/2/operation": "replace", "/changes/0/path": "/~2", "/changes/2": nil,
	} {
		doc := authorDraftFixture()
		tokens, _ := stateTokens(path)
		if _, issue := statePut(doc, tokens, value, false); issue != nil {
			t.Fatal("bad fixture", path)
		}
		if _, result := legacyAuthorCandidate(string(encoded(doc))); result.Data != nil {
			t.Error("accepted invalid draft", path)
		}
	}
}
