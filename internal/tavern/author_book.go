package tavern

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Only standalone authoring drafts have an empty card owner. They can
// supply a new local book, never a pack or an update to the captured ID.
func authorBookDir(root string) (string, error) {
	dir := filepath.Join(root, "lorebooks")
	if info, err := os.Lstat(dir); err == nil && !info.IsDir() || err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", errPackStorage
	}
	return dir, nil
}

func (l *Library) BookAuthorDrafts() ([]PackAuthorDraft, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	root, err := l.root()
	if err != nil {
		return nil, err
	}
	dir, err := authorBookDir(root)
	if err != nil {
		return nil, err
	}
	return listAuthorDrafts(dir, "")
}

func (l *Library) SaveAuthorBook(draftID string, revision int, bookID string) (BookInfo, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	root, err := l.root()
	if err != nil {
		return BookInfo{}, err
	}
	dir, err := authorBookDir(root)
	if err != nil {
		return BookInfo{}, err
	}
	draft, err := readAuthorDraft(dir, "", draftID)
	if err != nil || draft.Revision != revision {
		return BookInfo{}, errPackDraftStale
	}
	books, err := draft.selectedBooks(draftID, []string{bookID})
	if err != nil {
		return BookInfo{}, errPackDraftStale
	}
	return l.saveAuthorBook(dir, books[0])
}

func (l *Library) saveAuthorBook(dir string, raw []byte) (BookInfo, error) {
	if _, err := parseAuthorBook(raw); err != nil {
		return BookInfo{}, errPackDraftStale
	}
	id, err := saveNewBook(dir, raw)
	if err != nil {
		return BookInfo{}, errPackStorage
	}
	info, _, err := l.readBooks("", []string{id}, nil, nil)
	if err != nil || len(info) != 1 {
		return BookInfo{}, errPackStorage
	}
	return info[0], nil
}

func parseAuthorBook(raw []byte) (worldBook, error) {
	doc := authorObject(string(raw))
	if _, entries := doc["entries"]; !entries {
		book, _ := doc["book"].(storyObject)
		if !validAuthorBook(doc, "dshgo-lorebook") || !validAuthorBook(book, "st-json") ||
			doc["importReport"] != nil && !validAuthorReport(doc["importReport"]) {
			return worldBook{}, errBook
		}
	}
	return parseBook(raw)
}

// Dart's Save As decodes the stored report with TavernImportReport.fromJson.
// Preserve its bytes, including stale findings, without trusting or publishing them.
func validAuthorReport(value any) bool {
	report, _ := value.(storyObject)
	kind, _ := report["kind"].(string)
	verdict, _ := report["verdict"].(string)
	checked, _ := report["checkedAt"].(string)
	_, fingerprint := report["fingerprint"].(string)
	counts, _ := report["counts"].(storyObject)
	findings, _ := report["findings"].([]any)
	if report["version"] != json.Number("1") || !fingerprint || counts == nil || findings == nil ||
		!slices.Contains([]string{"character", "preset", "lorebook", "regex"}, kind) ||
		!slices.Contains([]string{"usable", "partial", "preserveOnly"}, verdict) {
		return false
	}
	if _, err := time.Parse(time.RFC3339Nano, checked); err != nil {
		if _, err := time.Parse("2006-01-02T15:04:05", checked); err != nil {
			return false
		}
	}
	if level, ok := storyInt(report["renderLevel"]); report["renderLevel"] != nil && (!ok || level > 2) {
		return false
	}
	for _, count := range counts {
		if _, ok := stateNativeInt(count); !ok {
			return false
		}
	}
	for _, item := range findings {
		finding, _ := item.(storyObject)
		k, _ := finding["kind"].(string)
		if !slices.Contains([]string{"unsupported", "conditional", "deferred", "invalid", "unknown"}, k) {
			return false
		}
		for _, key := range []string{"path", "code", "message", "identifier"} {
			if _, ok := finding[key].(string); !ok && (key != "identifier" || finding[key] != nil) {
				return false
			}
		}
		for _, key := range []string{"line", "offset"} {
			if _, ok := stateNativeInt(finding[key]); !ok && finding[key] != nil {
				return false
			}
		}
	}
	return true
}
