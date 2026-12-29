package desktop

import (
	"maps"
	"slices"
	"strings"

	"github.com/Swkings/dsh-Go/internal/privacy"
	"github.com/rivo/uniseg"
)

type WorkspaceOrganization struct {
	Pinned []string          `json:"pinned,omitempty"`
	Groups map[string]string `json:"groups,omitempty"`
	Recent []string          `json:"recent,omitempty"`
}

func (o WorkspaceOrganization) equal(other WorkspaceOrganization) bool {
	return slices.Equal(o.Pinned, other.Pinned) && maps.Equal(o.Groups, other.Groups) && slices.Equal(o.Recent, other.Recent)
}

func (o WorkspaceOrganization) clean() WorkspaceOrganization {
	var out WorkspaceOrganization
	pinned := make(map[string]bool)
	for _, id := range o.Pinned {
		if id != "" && !pinned[id] {
			out.Pinned = append(out.Pinned, id)
			pinned[id] = true
		}
	}
	for id, name := range o.Groups {
		name = strings.TrimSpace(name)
		if id == "" || name == "" || uniseg.GraphemeClusterCount(name) > 24 || privacy.Sensitive(name) {
			continue
		}
		if out.Groups == nil {
			out.Groups = make(map[string]string)
		}
		out.Groups[id] = name
	}
	for _, dir := range o.Recent {
		if dir != "" && !slices.Contains(out.Recent, dir) && !privacy.Sensitive(dir) {
			out.Recent = append(out.Recent, dir)
			if len(out.Recent) == 4 {
				break
			}
		}
	}
	return out
}

type WorkspaceSelection struct {
	Scope       string `json:"scope"`
	WorkspaceID string `json:"workspaceId"`
	CanImport   bool   `json:"canImport,omitempty"`
	// Omitted by selection-only callers. An explicit empty object clears the layout.
	Organization *WorkspaceOrganization `json:"organization,omitempty"`
}

func (s *Service) LoadWorkspaceSelection() (WorkspaceSelection, error) {
	target := s.draftTarget()
	if target.key == "" {
		return WorkspaceSelection{}, nil
	}
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	record, err := s.drafts.read()
	if err != nil {
		return WorkspaceSelection{}, err
	}
	if target != s.draftTarget() {
		return WorkspaceSelection{}, errDisconnected
	}
	result := WorkspaceSelection{
		Scope: target.key, WorkspaceID: record.Workspace[target.owner],
		CanImport: legacyHostSuffix(target.owner) != "",
	}
	if saved, ok := record.Organization[target.owner]; ok {
		org := saved.clean()
		result.Organization = &org
	}
	return result, nil
}

// Selecting all conversations forgets only this Host's workspace.
func (s *Service) SaveWorkspaceSelection(update WorkspaceSelection) error {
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
	changed := false
	if update.Organization != nil {
		before := record.Organization[target.owner]
		next := update.Organization.clean()
		changed = !before.equal(next)
		if len(next.Pinned)+len(next.Groups)+len(next.Recent) == 0 {
			delete(record.Organization, target.owner)
		} else {
			if record.Organization == nil {
				record.Organization = make(map[string]WorkspaceOrganization)
			}
			record.Organization[target.owner] = next
		}
	}
	if !changed && record.Workspace[target.owner] == update.WorkspaceID {
		return nil
	}
	if update.WorkspaceID == "" {
		delete(record.Workspace, target.owner)
	} else {
		if record.Workspace == nil {
			record.Workspace = make(map[string]string)
		}
		record.Workspace[target.owner] = update.WorkspaceID
	}
	return s.drafts.write(record)
}
