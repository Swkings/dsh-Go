package tavern

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
)

// A draft with N characters and M books stores each book once. Each card
// projection commits to these exact bytes and assigns its own selection IDs.
type authorSharedBook struct {
	Raw  []byte
	Save bool
}

func authorBookSetID(source [32]byte, raw []byte) string {
	return legacyID("author-books:"+string(source[:]), string(raw))
}

func (m *migration) stageAuthorPart(id, suffix string, raw []byte) error {
	dir, err := authorBookDir(m.root)
	if err != nil {
		return err
	}
	added, err := m.stageAuthorFile(dir, id+suffix, raw)
	if added || err != nil {
		return err
	}
	existing, err := readAuthorPart(dir, id, suffix)
	if err != nil || !bytes.Equal(existing, raw) {
		return errPackStorage
	}
	return nil
}

func readAuthorPart(dir, id, suffix string) ([]byte, error) {
	if !idPattern.MatchString(id) {
		return nil, errPackDraftStale
	}
	path := filepath.Join(dir, id+suffix)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errPackDraftStale
	}
	return os.ReadFile(path)
}

func (d *authorDraftFile) loadSharedBooks(root, draftID string) error {
	dir, err := authorBookDir(root)
	if err != nil {
		return err
	}
	raw, err := readAuthorPart(dir, d.BookSet, ".bookset")
	var books []authorSharedBook
	if err != nil || authorBookSetID(d.Source, raw) != d.BookSet || json.Unmarshal(raw, &books) != nil || len(books) == 0 {
		return errPackDraftStale
	}
	d.saveBooks = make(map[string][]byte)
	for i, b := range books {
		// Save As retains the local import report. It must never accompany
		// a pack resource, which may only contain the actual /book value.
		book, _, err := draftPackBook(b.Raw)
		if err != nil {
			return errPackDraftStale
		}
		d.Books = append(d.Books, book)
		if b.Save {
			d.saveBooks[authorBookID(draftID, i)] = b.Raw
		}
	}
	return nil
}

func validAuthorCard(raw []byte) bool {
	doc := authorObject(string(raw))
	_, version := doc["spec_version"].(string)
	if doc["spec"] != "chara_card_v3" || !version {
		return false
	}
	_, err := decodeCard("", raw)
	return err == nil
}

func (l *Library) selectedAuthorDraft(cardID, draftID string, revision int) (authorDraftFile, error) {
	dir, err := l.directory(cardID)
	if err != nil {
		return authorDraftFile{}, errPackDraftStale
	}
	draft, err := readAuthorDraft(dir, cardID, draftID)
	if err != nil || !draft.Multiple || draft.Revision != revision {
		return authorDraftFile{}, errPackDraftStale
	}
	return draft, nil
}

// SaveAuthorCard is the character Save As mode with no external media.
// A new identity gets only the selected V3 JSON, no chats or grants.
func (l *Library) SaveAuthorCard(cardID, draftID string, revision int) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	draft, err := l.selectedAuthorDraft(cardID, draftID, revision)
	if err != nil || len(draft.Candidate) == 0 {
		return "", errPackDraftStale
	}
	id := rand.Text()
	dir, err := l.directory(id)
	if err != nil || os.Mkdir(dir, 0700) != nil {
		return "", errPackStorage
	}
	if err := save(filepath.Join(dir, "card"), draft.Candidate); err != nil {
		os.Remove(dir)
		return "", errPackStorage
	}
	return id, nil
}

func (l *Library) SaveCardAuthorBook(cardID, draftID string, revision int, bookID string) (BookInfo, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	draft, err := l.selectedAuthorDraft(cardID, draftID, revision)
	if err != nil || draft.saveBooks[bookID] == nil {
		return BookInfo{}, errPackDraftStale
	}
	root, err := l.root()
	if err != nil {
		return BookInfo{}, err
	}
	return l.saveAuthorBook(filepath.Join(root, "lorebooks"), draft.saveBooks[bookID])
}
