package tavern

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type PackAuthorDraft struct {
	ID            string            `json:"id"`
	Revision      int               `json:"revision"`
	Changes       int               `json:"changes"`
	ChangeOptions []PackDraftChange `json:"changeOptions,omitempty"`
	UpdatedAt     int64             `json:"updatedAt"`
	HasDefinition bool              `json:"hasDefinition"`
	Books         []BookInfo        `json:"books,omitempty"`
	Multiple      bool              `json:"multiple,omitempty"`
	CanSaveCard   bool              `json:"canSaveCard,omitempty"`
	SaveBookIDs   []string          `json:"saveBookIds,omitempty"`
}

// Data holds only the candidate's unwrapped data.extensions.dshgo. Books
// retain the local envelope for Save As, never for card pack exports.
// Omit Books on single-card drafts so existing IDs stay valid.
type authorDraftFile struct {
	Revision  int
	Changes   int
	UpdatedAt int64
	Source    [32]byte
	Data      json.RawMessage
	Books     [][]byte `json:",omitempty"`
	Multiple  bool     `json:",omitempty"`
	Candidate []byte   `json:",omitempty"`
	BookSet   string   `json:",omitempty"`
	History   string   `json:",omitempty"`
	Primary   int      `json:",omitempty"`
	history   *authorHistory
	saveBooks map[string][]byte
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
		draft.Revision < 1 || draft.Data == nil || cardID == "" && (len(draft.Books) == 0 || string(draft.Data) != "{}") {
		return authorDraftFile{}, errPackDraftStale
	}
	if draft.Multiple {
		if cardID == "" || len(draft.Books) != 0 || len(draft.Candidate) != 0 && !validAuthorCard(draft.Candidate) {
			return authorDraftFile{}, errPackDraftStale
		}
		if draft.BookSet != "" {
			if err := draft.loadSharedBooks(filepath.Dir(dir), id); err != nil {
				return authorDraftFile{}, err
			}
		}
	}
	if draft.History != "" {
		if err := draft.loadHistory(filepath.Dir(dir)); err != nil {
			return authorDraftFile{}, err
		}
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
	return listAuthorDrafts(dir, cardID)
}

func listAuthorDrafts(dir, cardID string) ([]PackAuthorDraft, error) {
	items, err := os.ReadDir(dir)
	if cardID == "" && errors.Is(err, os.ErrNotExist) {
		return []PackAuthorDraft{}, nil
	}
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
		item.Multiple = draft.Multiple
		if draft.history != nil {
			item.ChangeOptions = draft.history.options(draft.Primary)
		}
		item.CanSaveCard = draft.Multiple && len(draft.Candidate) != 0
		for i, raw := range draft.Books {
			var book worldBook
			if cardID == "" {
				book, err = parseAuthorBook(raw)
			} else {
				book, _, err = packWorldBook(raw)
			}
			if err != nil {
				return nil, errPackDraftStale
			}
			bookID := authorBookID(id, i)
			// A final title may itself be an edit the user will deselect.
			if draft.history != nil {
				book.Name = ""
			}
			item.Books = append(item.Books, BookInfo{ID: bookID, Name: book.Name, Entries: len(book.Entries)})
			if draft.saveBooks[bookID] != nil {
				item.SaveBookIDs = append(item.SaveBookIDs, bookID)
			}
		}
		out = append(out, item)
	}
	slices.SortFunc(out, func(a, b PackAuthorDraft) int {
		return cmp.Or(cmp.Compare(b.UpdatedAt, a.UpdatedAt), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}
