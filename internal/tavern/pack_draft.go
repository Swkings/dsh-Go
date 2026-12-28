package tavern

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
)

type PackDraftPreview struct {
	PreviewID      string   `json:"previewId"`
	HasDefinition  bool     `json:"hasDefinition"`
	Resources      int      `json:"resources"`
	Entries        int      `json:"entries"`
	Issues         []string `json:"issues"`
	AppliedChanges *int     `json:"appliedChanges,omitempty"`
	Media          int      `json:"media,omitempty"`
}

var (
	errPackDraftEmpty = errors.New("tavern/pack-draft-empty")
	errPackDraftStale = errors.New("tavern/pack-draft-stale")
)

func (l *Library) PackDraftSources(cardID string) ([]BookInfo, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	dir, err := l.directory(cardID)
	if err != nil {
		return nil, err
	}
	if _, err = l.currentCard(dir); err != nil {
		return nil, errPackStorage
	}
	ids, err := l.standaloneBookIDs()
	if err != nil {
		return nil, errPackStorage
	}
	info, _, err := l.readBooks(cardID, ids, nil, nil)
	if err != nil {
		return nil, errPackStorage
	}
	return info, nil
}

func (l *Library) PreviewPackDraft(req PackDraftRequest) (PackDraftPreview, error) {
	preview, _, err := l.capturePackDraft(req)
	return preview, err
}

func (l *Library) ExportPackDraft(req PackDraftRequest, expectedPreviewID string) ([]byte, error) {
	if expectedPreviewID == "" {
		return nil, errPackDraftStale
	}
	preview, raw, err := l.capturePackDraft(req)
	if errors.Is(err, errPackDraftMedia) {
		return nil, errPackDraftStale
	}
	if err != nil {
		return nil, err
	}
	if preview.PreviewID != expectedPreviewID {
		return nil, errPackDraftStale
	}
	return raw, nil
}

// Read one consistent set of sources. Never keep a lock or a private copy
// of the user's card while waiting for confirmation in the WebView.
func (l *Library) draftSources(req PackDraftRequest) ([]byte, [][]byte, []draftAsset, error) {
	if strings.TrimSpace(req.PackID) == "" || strings.TrimSpace(req.PackVersion) == "" {
		return nil, nil, nil, errPackInvalid
	}
	if len(req.BookIDs)+len(req.MediaIDs) >= packMaxEntries {
		return nil, nil, nil, errPackLimit
	}
	if req.SelectChanges && req.DraftID == "" || !req.SelectChanges && req.ChangeNumbers != nil {
		return nil, nil, nil, errDraftSelection
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	dir, err := l.directory(req.CardID)
	if err != nil {
		return nil, nil, nil, err
	}
	card, books, err := l.draftDocuments(dir, req)
	if err != nil || len(req.MediaIDs) == 0 {
		return card, books, nil, err
	}
	media, err := draftMedia(dir, req.DraftID, req.MediaIDs)
	return card, books, media, err
}

func (l *Library) draftDocuments(dir string, req PackDraftRequest) ([]byte, [][]byte, error) {
	if req.DraftID != "" || req.DraftRevision != 0 {
		draft, err := readAuthorDraft(dir, req.CardID, req.DraftID)
		if err != nil || req.DraftRevision != draft.Revision {
			return nil, nil, errPackDraftStale
		}
		if req.SelectChanges {
			if err := draft.replay(req); err != nil {
				return nil, nil, err
			}
		}
		books, err := draft.selectedBooks(req.DraftID, req.BookIDs)
		return draft.Data, books, err
	}
	card, err := l.currentCard(dir)
	if err != nil {
		return nil, nil, errPackStorage
	}
	seen := map[string]bool{}
	books := make([][]byte, 0, len(req.BookIDs))
	for _, id := range req.BookIDs {
		if id == embeddedBook || !idPattern.MatchString(id) || seen[id] {
			return nil, nil, errPackInvalid
		}
		seen[id] = true
		data, err := l.bookData(req.CardID, id)
		if err != nil {
			return nil, nil, errPackStorage
		}
		books = append(books, data)
	}
	return card, books, nil
}

func (l *Library) capturePackDraft(req PackDraftRequest) (PackDraftPreview, []byte, error) {
	if req.SelectChanges {
		req.ChangeNumbers = slices.Clone(req.ChangeNumbers)
		slices.Sort(req.ChangeNumbers)
	}
	card, books, media, err := l.draftSources(req)
	if err != nil {
		return PackDraftPreview{}, nil, err
	}
	manifest, files, err := draftPackParts(card, req, books)
	if err != nil {
		return PackDraftPreview{}, nil, err
	}
	_, present := manifest["dshgo"]
	if !present && len(books) == 0 && len(media) == 0 {
		return PackDraftPreview{}, nil, errPackDraftEmpty
	}
	if len(media) > 0 {
		addDraftMedia(manifest, files, media)
	}
	raw, err := encodePack(manifest, files)
	if err != nil {
		return PackDraftPreview{}, nil, err
	}
	inspection, err := inspectPack(decodedPack{manifest: manifest, files: files})
	if err != nil {
		return PackDraftPreview{}, nil, err
	}
	v := PackVersion{Manifest: manifest, Inspection: inspection}
	v.describe()
	preview := PackDraftPreview{HasDefinition: present, Resources: len(v.Resources), Issues: v.Issues, Media: len(media)}
	if req.SelectChanges {
		preview.AppliedChanges = new(len(req.ChangeNumbers))
	}
	ext, _ := manifest["dshgo"].(storyObject)
	state, _ := ext["state"].(storyObject)
	if _, exists := state["schema"]; exists && len(req.SchemaRoots) == 0 {
		preview.Issues = append(preview.Issues, "schema_roots_required")
	}
	for _, resource := range v.Resources {
		preview.Entries += resource.Entries
		for _, code := range resource.Issues {
			if !slices.Contains(preview.Issues, code) {
				preview.Issues = append(preview.Issues, code)
			}
		}
	}
	// Include the full source revisions, even when only an unexported field
	// changed. No source data, diagnostic paths or file names cross the bridge.
	sources := [][32]byte{sha256.Sum256(card)}
	for _, data := range books {
		sources = append(sources, sha256.Sum256(data))
	}
	preview.PreviewID = fmt.Sprintf("%x", sha256.Sum256(encoded([]any{req, sources, sha256.Sum256(raw), preview})))
	return preview, raw, nil
}
