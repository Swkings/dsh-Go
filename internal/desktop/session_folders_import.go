package desktop

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/privacy"
)

var (
	errDrawerFile        = errors.New("drawer/invalid-file")
	errDrawerUnavailable = errors.New("drawer/unavailable")
	errDrawerOccupied    = errors.New("drawer/not-empty")
	errDrawerExpired     = errors.New("drawer/expired")
	errDrawerList        = errors.New("drawer/list-failed")
)

type LegacySessionFolders struct {
	PreviewID string `json:"previewId"`
	Folders   int    `json:"folders"`
	Sessions  int    `json:"sessions"`
	Skipped   int    `json:"skipped"`
	Masked    int    `json:"masked"`
	Sort      string `json:"sort"`
}

type pendingFolderImport struct {
	id   string
	page SessionFolders
}

// Only an authenticated, remembered pairing has the same public key hash
// on both clients. Names, addresses and a Relay ID cannot identify a Host.
func legacyDrawerKey(owner string) string {
	switch owner {
	case "local":
		return "drawer.view.computer.this"
	case "mobile":
		return "drawer.view.local.local"
	}
	if id, ok := strings.CutPrefix(owner, "pair:"); ok && id != "" {
		return "drawer.view.computer." + id
	}
	return ""
}

func legacyDrawer(data []byte, key string) (SessionFolders, error) {
	raw, err := preferenceValue(data, key, errDrawerFile)
	var view map[string]any
	if err != nil || json.Unmarshal(raw, &view) != nil {
		return SessionFolders{}, errDrawerFile
	}
	rows, ok := view["folders"].([]any)
	if !ok {
		return SessionFolders{}, errDrawerFile
	}
	page := SessionFolders{Sort: "activity"}
	if view["sort"] == "created" {
		page.Sort = "created"
	}
	for _, item := range rows {
		row, _ := item.(map[string]any)
		var f SessionFolder
		f.ID, _ = row["id"].(string)
		f.Name, _ = row["name"].(string)
		f.Name = strings.TrimSpace(f.Name)
		// Check the entire name before applying the 20-grapheme limit.
		if privacy.UnsafeLabel(strings.ReplaceAll(strings.ReplaceAll(f.Name, "\u200d", ""), "：", ":")) {
			f.Name = "••••••"
		}
		f.Collapsed = row["collapsed"] == true
		if tint, ok := row["tint"].(float64); ok && tint == float64(int(tint)) {
			f.Tint = new(int(tint))
		}
		switch emoji, _ := row["emoji"].(string); emoji {
		case "📁", "💼", "🧪", "📚", "🛠️", "💡", "🎯", "⭐", "🎨":
			f.Emoji = emoji
		}
		ids, _ := row["sessions"].([]any)
		for _, id := range ids {
			if value, ok := id.(string); ok {
				f.SessionIDs = append(f.SessionIDs, value)
			}
		}
		page.Folders = append(page.Folders, f)
	}
	page.Folders = cleanSessionFolders(page.Folders)
	return page, nil
}

func (s *Service) PreviewLegacySessionFolders(ctx context.Context, scope string) (*LegacySessionFolders, error) {
	return s.previewLegacySessionFolders(ctx, scope, func(invalid error) ([]byte, error) {
		if s.readPrefs != nil {
			return s.readPrefs(ctx)
		}
		return openPreferences(invalid)
	})
}

func (s *Service) previewLegacySessionFolders(ctx context.Context, scope string, pick func(error) ([]byte, error)) (*LegacySessionFolders, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	target := s.draftTarget()
	if scope == "" || scope != target.key {
		return nil, errDisconnected
	}
	key := legacyDrawerKey(target.owner)
	if key == "" {
		return nil, errDrawerUnavailable
	}
	current, err := s.LoadSessionFolders()
	if err != nil {
		return nil, err
	}
	if len(current.Folders) != 0 {
		return nil, errDrawerOccupied
	}
	pending := new(pendingFolderImport)
	s.mu.Lock()
	if scope != s.draftScope.key {
		s.mu.Unlock()
		return nil, errDisconnected
	}
	c := s.client
	s.folderPlan = pending
	s.mu.Unlock()
	data, err := pick(errDrawerFile)
	if err != nil || data == nil {
		return nil, err
	}
	if s.draftTarget() != target {
		return nil, errDisconnected
	}
	page, err := legacyDrawer(data, key)
	if err != nil {
		return nil, err
	}
	rows, err := c.Sessions(ctx)
	if s.draftTarget().key != scope {
		return nil, errDisconnected
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, errDrawerList
	}
	info := matchDrawerMembers(&page, rows)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.draftScope != target {
		return nil, errDisconnected
	}
	if pending != s.folderPlan {
		return nil, errDrawerExpired
	}
	pending.id, pending.page = info.PreviewID, page
	return &info, nil
}

// The unfiltered list includes archived and out-of-workspace members.
// Only the intersection may be stored, never unrelated IDs from the file.
func matchDrawerMembers(page *SessionFolders, rows []dsh.Session) LegacySessionFolders {
	known := make(map[string]bool, len(rows))
	for _, row := range rows {
		known[row.SessionID] = true
	}
	info := LegacySessionFolders{PreviewID: rand.Text(), Folders: len(page.Folders), Sort: page.Sort}
	for i, f := range page.Folders {
		page.Folders[i].ID = rand.Text()
		if f.Name == "••••••" {
			info.Masked++
		}
		ids := make([]string, 0, len(f.SessionIDs))
		for _, id := range f.SessionIDs {
			if known[id] && !privacy.UnsafeLabel(id) {
				ids = append(ids, id)
				info.Sessions++
			} else {
				info.Skipped++
			}
		}
		page.Folders[i].SessionIDs = ids
	}
	return info
}

func (s *Service) ApplyLegacySessionFolders(ctx context.Context, scope, previewID string, includeSort bool) error {
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	target := s.draftTarget()
	if scope == "" || scope != target.key {
		return errDisconnected
	}
	if legacyDrawerKey(target.owner) == "" {
		return errDrawerUnavailable
	}
	record, err := s.drafts.read()
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	if s.draftScope != target {
		s.mu.Unlock()
		return errDisconnected
	}
	pending := s.folderPlan
	if pending == nil || previewID == "" || previewID != pending.id {
		s.mu.Unlock()
		return errDrawerExpired
	}
	s.folderPlan = nil
	s.mu.Unlock()
	if len(record.Folders[target.owner]) != 0 {
		return errDrawerOccupied
	}
	page := pending.page
	if !includeSort {
		page.Sort = ""
	}
	if err := s.writeSessionFolders(record, target, page); err != nil {
		return err
	}
	if target != s.draftTarget() {
		return errDisconnected
	}
	return nil
}
