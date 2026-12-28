package tavern

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type PackAuthorDraft struct {
	ID        string `json:"id"`
	Revision  int    `json:"revision"`
	Changes   int    `json:"changes"`
	UpdatedAt int64  `json:"updatedAt"`
}

// Immutable export projection. Data contains only the candidate's unwrapped
// data.extensions.dshgo. Source covers even edits outside that projection.
type authorDraftFile struct {
	Revision  int
	Changes   int
	UpdatedAt int64
	Source    [32]byte
	Data      json.RawMessage
}

func authorDraftID(cardID string, raw []byte) string {
	return legacyID("author-draft:"+cardID, string(raw))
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
		out = append(out, PackAuthorDraft{id, draft.Revision, draft.Changes, draft.UpdatedAt})
	}
	slices.SortFunc(out, func(a, b PackAuthorDraft) int {
		return cmp.Or(cmp.Compare(b.UpdatedAt, a.UpdatedAt), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}
