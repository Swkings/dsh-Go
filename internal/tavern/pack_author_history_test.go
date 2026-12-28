package tavern

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func migratedAuthorRevision(t *testing.T, doc storyObject, history bool) (*Library, PackAuthorDraft, PackDraftRequest) {
	t.Helper()
	source := legacyGroupFixture(t)
	fixtureSQL(t, source, "INSERT INTO authoring_drafts VALUES ('draft',4,'"+string(encoded(doc))+"',1,3000);")
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	m, err := l.Preview(t.Context(), source)
	if err != nil || m.SelectableDrafts != 1 || m.Drafts != 1 {
		t.Fatal("expected selectable revision", err)
	}
	if history {
		err = l.ConfirmMigrationWithHistory(t.Context(), m.ID, false, true)
	} else {
		err = l.Confirm(t.Context(), m.ID)
	}
	if err != nil {
		t.Fatal(err)
	}
	again, err := l.Preview(t.Context(), source)
	if err != nil || again.Drafts != 0 || again.SelectableDrafts != 0 || again.SkippedDrafts != 1 {
		t.Fatal("revision was not recognized", err)
	}
	if err := l.ConfirmMigrationWithHistory(t.Context(), again.ID, false, !history); err != nil {
		t.Fatal(err)
	}
	l = &Library{dir: l.dir}
	t.Cleanup(l.Close)
	card := legacyID("card", "card")
	list, err := l.PackAuthorDrafts(card)
	if err != nil || len(list) != 1 || (list[0].ChangeOptions != nil) != history {
		t.Fatal("re-import changed the original choice", err)
	}
	return l, list[0], PackDraftRequest{
		CardID: card, PackID: "example", PackVersion: "1", DraftID: list[0].ID, DraftRevision: 4, SelectChanges: true,
	}
}

func TestPackAuthorHistoryConsent(t *testing.T) {
	l, _, req := migratedAuthorRevision(t, authorDraftFixture(), false)
	paths, err := filepath.Glob(filepath.Join(l.dir, "lorebooks", "*.history"))
	if err != nil || len(paths) != 0 {
		t.Fatal("consent was not given for history storage")
	}
	if _, err := l.PreviewPackDraft(req); !errors.Is(err, errDraftSelection) {
		t.Fatal("history unavailable, must not export the full revision", err)
	}
	req.SelectChanges = false
	if p, err := l.PreviewPackDraft(req); err != nil || !p.HasDefinition || p.AppliedChanges != nil {
		t.Fatal("default candidate unavailable", err)
	}
}

func TestPackAuthorHistorySelection(t *testing.T) {
	l, draft, req := migratedAuthorRevision(t, authorDraftFixture(), true)
	opts := draft.ChangeOptions
	if len(opts) != 6 || opts[2].Kind != "other" || !slices.Equal(opts[2].DependsOn, []int{2}) ||
		opts[5].Kind != "definition" || opts[5].Operation != "remove" {
		t.Fatal("lost original order or dependency")
	}
	for _, text := range []string{"private-", "a/b", "property", "rename", "/data/", "character:card"} {
		if bytes.Contains(encoded(draft), []byte(text)) {
			t.Fatal("private change escaped in summary")
		}
	}
	for _, numbers := range [][]int{{0}, {7}, {1, 1}} {
		req.ChangeNumbers = numbers
		if _, err := l.PreviewPackDraft(req); !errors.Is(err, errDraftSelection) {
			t.Fatal("accepted invalid change numbers", err)
		}
	}
	req.ChangeNumbers = []int{1, 2, 4}
	if _, err := l.PreviewPackDraft(req); !errors.Is(err, errDraftDependency) {
		t.Fatal("ignored a dependency outside the declaration", err)
	}
	req.SelectChanges, req.ChangeNumbers = false, []int{}
	if _, err := l.PreviewPackDraft(req); !errors.Is(err, errDraftSelection) {
		t.Fatal("implicit selection fell back to the full revision", err)
	}
	req.SelectChanges, req.ChangeNumbers = true, []int{6, 1, 2}
	p, err := l.PreviewPackDraft(req)
	if err != nil || p.AppliedChanges == nil || *p.AppliedChanges != 3 {
		t.Fatal("selection not acknowledged", err)
	}
	req.ChangeNumbers = []int{1, 2, 6}
	raw, err := l.ExportPackDraft(req, p.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	pack, err := decodePack(raw)
	want := storyJSON([]byte(`{"v":1,"~":[0],"state":{"schema":{"type":"object","properties":{"a/b":{"type":"integer"}}}}}`))
	if err != nil || !stateEqual(pack.manifest["dshgo"], want) {
		t.Fatal("deselected changes affected the declaration", err)
	}
	// The rename is invisible in the pack. Its checkbox still changes consent.
	req.ChangeNumbers = []int{1, 2, 3, 6}
	if _, err := l.ExportPackDraft(req, p.PreviewID); !errors.Is(err, errPackDraftStale) {
		t.Fatal("reused confirmation after a selection change", err)
	}
	req.ChangeNumbers = []int{1, 2, 6}
	paths, err := filepath.Glob(filepath.Join(l.dir, "lorebooks", "*.history"))
	if err != nil || len(paths) != 1 {
		t.Fatal("missing history")
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	fixtureFile(t, paths[0], append(data, ' '))
	if _, err := l.ExportPackDraft(req, p.PreviewID); !errors.Is(err, errPackDraftStale) {
		t.Fatal("reused confirmation after history changed", err)
	}
}

func TestPackAuthorHistoryBooks(t *testing.T) {
	l, draft, req := migratedAuthorRevision(t, authorBooksFixture(), true)
	if draft.HasDefinition || draft.Books[0].Name != "" || draft.ChangeOptions[0].Book != 1 {
		t.Fatal("unexpected final projection")
	}
	req.BookIDs = []string{draft.Books[0].ID}
	base, err := l.PreviewPackDraft(req)
	if err != nil || !base.HasDefinition || base.AppliedChanges == nil || *base.AppliedChanges != 0 {
		t.Fatal("baseline lost its original declaration", err)
	}
	req.ChangeNumbers = []int{1, 2}
	p, err := l.PreviewPackDraft(req)
	if err != nil || p.HasDefinition {
		t.Fatal("removed declaration remained present", err)
	}
	raw, err := l.ExportPackDraft(req, p.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	pack, err := decodePack(raw)
	if err != nil || string(pack.files["lorebooks/1.json"]) != `{"entries":{"a/b~":{"content":"replace"}},"name":"Captured"}` {
		t.Fatal("book contains local metadata or an unselected edit", err)
	}
}

func TestPackAuthorHistoryBOMAndNull(t *testing.T) {
	doc := authorBooksFixture()
	src := legacyConfigRows(doc["sources"])[1]
	const original = "\uFEFF{\r\n \"entries\":{ \"0\":{\"content\":\"old\"} }\r\n}\r\n"
	src["base"], src["rawText"], src["sourceFormat"] = authorObject(original), original, "st-json"
	doc["changes"] = storyJSON([]byte(`[
		{"id":"a","physicalResourceId":"lorebook:world","operation":"set","path":"/name","value":"new","dependsOn":[]},
		{"id":"b","physicalResourceId":"character:card","operation":"set","path":"/data/extensions/dshgo","value":null,"dependsOn":[]}
	]`))
	l, draft, req := migratedAuthorRevision(t, doc, true)
	req.BookIDs, req.ChangeNumbers = []string{draft.Books[0].ID}, []int{2}
	p, err := l.PreviewPackDraft(req)
	if err != nil || !p.HasDefinition {
		t.Fatal("explicit null confused with removal", err)
	}
	raw, err := l.ExportPackDraft(req, p.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	pack, err := decodePack(raw)
	if decl, ok := pack.manifest["dshgo"]; err != nil || !ok || decl != nil || string(pack.files["lorebooks/1.json"]) != original {
		t.Fatal("null or original bytes changed after deselecting edit", err)
	}
}

func TestPackAuthorHistorySafety(t *testing.T) {
	m := migration{cards: map[string]stagedCard{"card": {}}}
	project := func(doc storyObject) []byte {
		t.Helper()
		text := string(encoded(doc))
		choices, _ := legacyAuthorCandidates(text)
		if len(choices) != 1 {
			t.Fatal("full revision should still be supported")
		}
		return m.projectAuthorHistory(text, choices)
	}
	var history authorHistory
	if json.Unmarshal(project(authorDraftFixture()), &history) != nil || len(history.Bases) != 1 {
		t.Fatal("invalid projected history")
	}
	if !stateEqual(storyJSON(history.Bases[-1].JSON), storyJSON([]byte(`{"old":"private-old","v":1,"~":[0]}`))) ||
		history.Steps[2].Value != nil || history.Steps[2].Path != nil {
		t.Fatal("retained card contents outside the declaration")
	}
	for _, value := range []any{"data:image/png;base64,AA==", storyObject{"authorityRevision": 1}, storyObject{"password": "fixture"}} {
		doc := authorDraftFixture()
		s := legacyConfigRows(doc["sources"])[0]
		token, _ := stateTokens("/data/extensions/dshgo/old")
		if _, issue := statePut(s["base"], token, value, false); issue != nil {
			t.Fatal("invalid fixture")
		}
		s["rawText"] = string(encoded(s["base"]))
		if project(doc) != nil {
			t.Fatal("retained unsafe historical data")
		}
	}
	doc := authorDraftFixture()
	doc["changes"] = storyJSON([]byte(`[{"id":"r","physicalResourceId":"character:card","dependsOn":[],
		"operation":"set","path":"/data/extensions","value":{"dshgo":{"v":1}}}]`))
	if project(doc) != nil {
		t.Fatal("ancestor replacement would require storing unrelated fields")
	}
}
