package tavern

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func standaloneDraftFixture() storyObject {
	raw := `{"name":"Atlas","entries":{"a/b~":{"content":"private-original"}}}`
	return storyObject{
		"version": 1,
		"sources": []any{storyObject{
			"target": storyObject{"kind": "lorebook", "id": "world"}, "present": true, "sourceFormat": "st-json",
			"rawText": raw, "base": authorObject(raw), "mediaRefs": []any{},
			"authorityRevision": storyObject{"domainId": "private-domain", "revision": 1},
		}},
		"changes": storyJSON([]byte(`[
			{"id":"set","physicalResourceId":"lorebook:world","operation":"set","path":"/entries/a~1b~0/content",
			 "dependsOn":[],"value":"private-revised"}
		]`)),
	}
}

func TestLegacyAuthorBookSaveAs(t *testing.T) {
	source := t.TempDir()
	db, err := os.ReadFile(fixtureDir + "spreset/schema17.sqlite3")
	if err != nil {
		t.Fatal(err)
	}
	fixtureFile(t, filepath.Join(source, legacyDB), db)
	if err := os.Mkdir(filepath.Join(source, "lorebooks"), 0700); err != nil {
		t.Fatal(err)
	}
	text := string(encoded(standaloneDraftFixture()))
	fixtureSQL(t, source, `PRAGMA foreign_keys=ON; DELETE FROM chats;
		INSERT INTO authoring_drafts VALUES ('first',2,'`+text+`',1,4000),('second',2,'`+text+`',1,3000);`)
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	if list, err := l.BookAuthorDrafts(); err != nil || len(list) != 0 {
		t.Fatal("empty library", err)
	}
	p, err := l.Preview(t.Context(), zipFixtureVersion(t, source, false, 17))
	if err != nil || p.Cards != 0 || p.Books != 0 || p.Drafts != 2 || p.BookDrafts != 2 || p.SkippedDrafts != 0 {
		t.Fatal("book-only backup", p, err)
	}
	if err := l.Confirm(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	list, err := l.BookAuthorDrafts()
	if err != nil || len(list) != 2 || list[0].UpdatedAt != 4000 || list[0].ID == list[1].ID ||
		list[0].HasDefinition || len(list[0].Books) != 1 || bytes.Contains(encoded(list), []byte("private-")) {
		t.Fatal("immutable book projections", err)
	}
	d, book := list[0], list[0].Books[0]
	if books, err := l.standaloneBookIDs(); err != nil || len(books) != 0 {
		t.Fatal("migration published an unconfirmed book", err)
	}
	card, err := l.Import(cardFixture(t, "v3.json"))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := l.New(card.ID, "User", "")
	if err != nil {
		t.Fatal(err)
	}
	original := []byte(`{"name":"Atlas","entries":{}}`)
	live, err := l.ImportBook(original)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", card.ID} {
		req := PackDraftRequest{CardID: id, DraftID: d.ID, DraftRevision: d.Revision, BookIDs: []string{book.ID}, PackID: "a", PackVersion: "1"}
		if _, err := l.PreviewPackDraft(req); err == nil {
			t.Fatal("standalone draft borrowed a card")
		}
	}
	for _, id := range []string{list[1].Books[0].ID, live, "", embeddedBook} {
		if _, err := l.SaveAuthorBook(d.ID, d.Revision, id); !errors.Is(err, errPackDraftStale) {
			t.Fatal("foreign book", err)
		}
	}
	if _, err := l.SaveAuthorBook(d.ID, d.Revision+1, book.ID); !errors.Is(err, errPackDraftStale) {
		t.Fatal("wrong revision", err)
	}
	saved, err := l.SaveAuthorBook(d.ID, d.Revision, book.ID)
	if err != nil || saved.ID == live || saved.Name != book.Name || saved.Entries != 1 || saved.Active || saved.Embedded {
		t.Fatal("new independent book", err)
	}
	reopened := &Library{dir: l.dir}
	t.Cleanup(reopened.Close)
	if raw, err := reopened.ExportBook("", live); err != nil || !bytes.Equal(raw, original) {
		t.Fatal("same-name book overwritten", err)
	}
	if raw, err := reopened.ExportBook("", saved.ID); err != nil || string(raw) != `{"entries":{"a/b~":{"content":"private-revised"}},"name":"Atlas"}` {
		t.Fatal("revision not applied", err)
	}
	if books, err := reopened.Books(card.ID, chat.ID); err != nil || len(books) < 2 {
		t.Fatal("book list", err)
	} else {
		for _, b := range books {
			if !b.Embedded && b.Active {
				t.Fatal("new book enabled")
			}
		}
	}
	if fresh, err := reopened.BookAuthorDrafts(); err != nil || !reflect.DeepEqual(fresh, list) {
		t.Fatal("Save As changed the draft", err)
	}
	if next, err := reopened.Preview(t.Context(), source); err != nil || next.Drafts != 0 || next.BookDrafts != 0 || next.SkippedDrafts != 2 {
		t.Fatal("repeated migration", err)
	}
	fixtureFile(t, filepath.Join(l.dir, "lorebooks", d.ID+".draft"), []byte("{}"))
	if _, err := reopened.SaveAuthorBook(d.ID, d.Revision, book.ID); !errors.Is(err, errPackDraftStale) {
		t.Fatal("changed draft", err)
	}
	if ids, err := reopened.standaloneBookIDs(); err != nil || len(ids) != 2 {
		t.Fatal("unexpected book count", err)
	}
}

func TestLegacyAuthorBookRejectInvalid(t *testing.T) {
	doc := standaloneDraftFixture()
	source := doc["sources"].([]any)[0].(storyObject)
	other := storyCopy(source).(storyObject)
	other["target"].(storyObject)["id"] = "other"
	doc["sources"] = []any{source, other}
	doc["changes"] = append(doc["changes"].([]any), storyObject{"id": "other", "physicalResourceId": "lorebook:other",
		"operation": "set", "path": "/name", "value": "changed", "dependsOn": []any{"set"}})
	if drafts, _ := legacyAuthorCandidates(string(encoded(doc))); len(drafts) != 0 {
		t.Fatal("cross-book dependency cannot be individually saved")
	}
	seed := standaloneDraftFixture()
	row := seed["sources"].([]any)[0].(storyObject)
	row["origin"], row["present"] = "seed", false
	if drafts, _ := legacyAuthorCandidates(string(encoded(seed))); len(drafts) != 0 {
		t.Fatal("seed has an authority revision")
	}
	for _, report := range []string{`{}`, `42`, `{"version":1,"kind":"lorebook","verdict":"usable","fingerprint":"",
		"checkedAt":"2026-01-01T00:00:00Z","counts":{},"findings":[{"kind":"unknown"}]}`} {
		if _, err := parseAuthorBook([]byte(`{"format":"dshgo-lorebook","version":1,"book":{"entries":{}},"importReport":` + report + `}`)); err == nil {
			t.Fatal("malformed report")
		}
	}
}
