package desktop

import (
	"strings"

	"github.com/rivo/uniseg"
)

type SessionFolder struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Tint       *int     `json:"tint"`
	Emoji      string   `json:"emoji"`
	Collapsed  bool     `json:"collapsed"`
	SessionIDs []string `json:"sessionIds"`
}

type SessionFolders struct {
	Scope     string          `json:"scope"`
	Folders   []SessionFolder `json:"folders"`
	Sort      string          `json:"sort,omitempty"`
	CanImport bool            `json:"canImport,omitempty"`
}

// DrawerView keeps the first valid definition of each folder, but the
// last folder assigning a conversation wins. A filtered session list is
// never evidence that an archived or out-of-workspace member was deleted.
func cleanSessionFolders(input []SessionFolder) []SessionFolder {
	folders := make([]SessionFolder, 0, len(input))
	seen := make(map[string]bool)
	owner := make(map[string]string)
	for _, f := range input {
		f.Name = strings.TrimSpace(f.Name)
		if f.ID == "" || seen[f.ID] || f.Name == "" {
			continue
		}
		seen[f.ID] = true
		g := uniseg.NewGraphemes(f.Name)
		end := 0
		for i := 0; i < 20 && g.Next(); i++ {
			_, end = g.Positions()
		}
		f.Name = f.Name[:end]
		if f.Tint != nil && (*f.Tint < 0 || *f.Tint >= 8) {
			f.Tint = nil
		}
		for _, id := range f.SessionIDs {
			owner[id] = f.ID
		}
		folders = append(folders, f)
	}
	for i, f := range folders {
		ids := make([]string, 0, len(f.SessionIDs))
		for _, id := range f.SessionIDs {
			if id != "" && owner[id] == f.ID {
				ids = append(ids, id)
				delete(owner, id)
			}
		}
		folders[i].SessionIDs = ids
	}
	return folders
}

func (s *Service) LoadSessionFolders() (SessionFolders, error) {
	target := s.draftTarget()
	page := SessionFolders{Scope: target.key, Folders: []SessionFolder{}, Sort: "activity"}
	if target.key == "" {
		return page, nil
	}
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	record, err := s.drafts.read()
	if err != nil {
		return SessionFolders{}, err
	}
	if target != s.draftTarget() {
		return SessionFolders{}, errDisconnected
	}
	page.Folders = cleanSessionFolders(record.Folders[target.owner])
	page.CanImport = legacyHostPreference(target.owner, "drawer.view") != ""
	if record.ByCreated[target.owner] {
		page.Sort = "created"
	}
	return page, nil
}

// The caller serializes complete snapshots. Removing a folder affects
// only this Host's local assignments, never the conversations themselves.
func (s *Service) SaveSessionFolders(update SessionFolders) error {
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	target := s.draftTarget()
	if update.Scope == "" || update.Scope != target.key {
		return errDisconnected
	}
	record, err := s.drafts.read()
	if err != nil {
		return err
	}
	if target != s.draftTarget() {
		return errDisconnected
	}
	return s.writeSessionFolders(record, target, update)
}

func (s *Service) writeSessionFolders(record draftArchive, target draftScope, update SessionFolders) error {
	// Older callers only send the folders. Keep their existing sort choice.
	changeSort := update.Sort != "" && record.ByCreated[target.owner] != (update.Sort == "created")
	if changeSort {
		if update.Sort == "created" {
			if record.ByCreated == nil {
				record.ByCreated = make(map[string]bool)
			}
			record.ByCreated[target.owner] = true
		} else {
			delete(record.ByCreated, target.owner)
		}
	}
	folders := cleanSessionFolders(update.Folders)
	if len(folders) == 0 {
		if _, ok := record.Folders[target.owner]; !ok && !changeSort {
			return nil
		}
		delete(record.Folders, target.owner)
	} else {
		if record.Folders == nil {
			record.Folders = make(map[string][]SessionFolder)
		}
		record.Folders[target.owner] = folders
	}
	return s.drafts.write(record)
}
