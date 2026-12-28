package tavern

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type PackAuthorDraft struct {
	ID            string     `json:"id"`
	Revision      int        `json:"revision"`
	Changes       int        `json:"changes"`
	UpdatedAt     int64      `json:"updatedAt"`
	HasDefinition bool       `json:"hasDefinition"`
	Books         []BookInfo `json:"books,omitempty"`
}

// Immutable export projection. Data contains only the candidate's unwrapped
// data.extensions.dshgo. Preserve book bytes including any BOM. Omit the
// field on single-card drafts so existing content-derived IDs stay valid.
type authorDraftFile struct {
	Revision  int
	Changes   int
	UpdatedAt int64
	Source    [32]byte
	Data      json.RawMessage
	Books     [][]byte `json:",omitempty"`
}

func authorDraftID(cardID string, raw []byte) string {
	return legacyID("author-draft:"+cardID, string(raw))
}

func authorBookID(draftID string, index int) string {
	return legacyID("author-book:"+draftID, strconv.Itoa(index))
}

func (d authorDraftFile) selectedBooks(draftID string, ids []string) ([][]byte, error) {
	selected := make(map[string]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}
	// The original source order, not checkbox order, determines local IDs.
	books := make([][]byte, 0, len(ids))
	for i, raw := range d.Books {
		if selected[authorBookID(draftID, i)] {
			books = append(books, raw)
		}
	}
	if len(books) != len(ids) {
		return nil, errPackInvalid
	}
	return books, nil
}

func readAuthorDraft(dir, cardID, id string) (authorDraftFile, error) {
	var draft authorDraftFile
	if !idPattern.MatchString(id) {
		return draft, errPackDraftStale
	}
	path := filepath.Join(dir, id+".draft")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return draft, errPackDraftStale
	}
	raw, err := os.ReadFile(path)
	if err != nil || authorDraftID(cardID, raw) != id || json.Unmarshal(raw, &draft) != nil ||
		draft.Revision < 1 || draft.Data == nil {
		return authorDraftFile{}, errPackDraftStale
	}
	return draft, nil
}

func (l *Library) PackAuthorDrafts(cardID string) ([]PackAuthorDraft, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	dir, err := l.directory(cardID)
	if err != nil {
		return nil, err
	}
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, errPackStorage
	}
	out := []PackAuthorDraft{}
	for _, entry := range items {
		id, ok := strings.CutSuffix(entry.Name(), ".draft")
		if !ok {
			continue
		}
		draft, err := readAuthorDraft(dir, cardID, id)
		if err != nil {
			return nil, err
		}
		_, present := stateLookup(storyJSON(draft.Data), []string{"extensions", "dshgo"})
		item := PackAuthorDraft{ID: id, Revision: draft.Revision, Changes: draft.Changes, UpdatedAt: draft.UpdatedAt, HasDefinition: present}
		for i, raw := range draft.Books {
			book, _, err := packWorldBook(raw)
			if err != nil {
				return nil, errPackDraftStale
			}
			item.Books = append(item.Books, BookInfo{ID: authorBookID(id, i), Name: book.Name, Entries: len(book.Entries)})
		}
		out = append(out, item)
	}
	slices.SortFunc(out, func(a, b PackAuthorDraft) int {
		return cmp.Or(cmp.Compare(b.UpdatedAt, a.UpdatedAt), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}
