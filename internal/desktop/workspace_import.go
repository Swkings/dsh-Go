package desktop

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

var (
	errWorkspaceFile        = errors.New("workspace-import/invalid-file")
	errWorkspaceCheck       = errors.New("workspace-import/check-failed")
	errWorkspaceOccupied    = errors.New("workspace-import/not-empty")
	errWorkspaceUnconfirmed = errors.New("workspace-import/unconfirmed")
)

type LegacyWorkspaceOrganization struct {
	PreviewID string `json:"previewId"`
	Pinned    int    `json:"pinned"`
	Grouped   int    `json:"grouped"`
	Skipped   int    `json:"skipped"`
}

type pendingWorkspaceImport struct {
	id  string
	org WorkspaceOrganization
}

// Flutter also stored selected and recent. Do not switch workspaces or
// import directory paths from the file.
type legacyWorkspacePrefs struct {
	Pinned []any          `json:"pinned"`
	Groups map[string]any `json:"groups"`
}

func (p legacyWorkspacePrefs) match(known map[string]bool) WorkspaceOrganization {
	org := WorkspaceOrganization{Groups: make(map[string]string)}
	for _, value := range p.Pinned {
		if id, ok := value.(string); ok && known[id] && !privacy.UnsafeLabel(id) {
			org.Pinned = append(org.Pinned, id)
		}
	}
	for id, value := range p.Groups {
		name, _ := value.(string)
		label := strings.ReplaceAll(strings.ReplaceAll(name, "\u200d", ""), "：", ":")
		if known[id] && !privacy.UnsafeLabel(id) && !privacy.UnsafeLabel(label) {
			org.Groups[id] = name
		}
	}
	return org.clean()
}

func (s *Service) PreviewLegacyWorkspaceOrganization(ctx context.Context, scope string) (*LegacyWorkspaceOrganization, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	target := s.draftTarget()
	if scope == "" || scope != target.key {
		return nil, errDisconnected
	}
	key := legacyHostPreference(target.owner, "workspaces")
	if key == "" {
		return nil, errDrawerUnavailable
	}
	current, err := s.LoadWorkspaceSelection()
	if err != nil {
		return nil, err
	}
	if org := current.Organization; org != nil && len(org.Pinned)+len(org.Groups) != 0 {
		return nil, errWorkspaceOccupied
	}
	plan := new(pendingWorkspaceImport)
	s.mu.Lock()
	if s.draftScope != target {
		s.mu.Unlock()
		return nil, errDisconnected
	}
	c := s.client
	s.layoutPlan = plan
	s.mu.Unlock()

	data, err := s.pickPreferences(ctx, errWorkspaceFile)
	if err != nil || data == nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.draftTarget() != target {
		return nil, errDisconnected
	}
	raw, err := preferenceValue(data, key, errWorkspaceFile)
	var prefs legacyWorkspacePrefs
	if err != nil || json.Unmarshal(raw, &prefs) != nil || prefs.Pinned == nil && prefs.Groups == nil {
		return nil, errWorkspaceFile
	}
	known, err := c.WorkspaceIDs(ctx)
	if err != nil {
		return nil, errWorkspaceCheck
	}
	org := prefs.match(known)
	result := &LegacyWorkspaceOrganization{
		Pinned: len(org.Pinned), Grouped: len(org.Groups),
		Skipped: len(prefs.Pinned) + len(prefs.Groups) - len(org.Pinned) - len(org.Groups),
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.draftScope != target {
		return nil, errDisconnected
	}
	if s.layoutPlan != plan {
		return nil, errDrawerExpired
	}
	if result.Pinned+result.Grouped > 0 {
		plan.id, plan.org = rand.Text(), org
		result.PreviewID = plan.id
	}
	return result, nil
}

func (s *Service) ApplyLegacyWorkspaceOrganization(ctx context.Context, scope, previewID string) (*WorkspaceOrganization, error) {
	s.mu.Lock()
	target := s.draftScope
	c, err := s.activeLocked()
	if err != nil || scope == "" || scope != target.key {
		s.mu.Unlock()
		return nil, errDisconnected
	}
	if legacyHostSuffix(target.owner) == "" {
		s.mu.Unlock()
		return nil, errDrawerUnavailable
	}
	plan := s.layoutPlan
	if plan == nil || previewID == "" || plan.id != previewID {
		s.mu.Unlock()
		return nil, errDrawerExpired
	}
	plan.id = ""
	s.mu.Unlock()

	known, err := c.WorkspaceIDs(ctx)
	if err != nil {
		return nil, errWorkspaceCheck
	}
	org := plan.org
	for _, id := range org.Pinned {
		if !known[id] {
			return nil, errDrawerExpired
		}
	}
	for id := range org.Groups {
		if !known[id] {
			return nil, errDrawerExpired
		}
	}
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	record, err := s.drafts.read()
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.draftScope != target {
		s.mu.Unlock()
		return nil, errDisconnected
	}
	if s.layoutPlan != plan {
		s.mu.Unlock()
		return nil, errDrawerExpired
	}
	s.layoutPlan = nil
	s.mu.Unlock()
	current := record.Organization[target.owner]
	if len(current.Pinned)+len(current.Groups) != 0 {
		return nil, errWorkspaceOccupied
	}
	org.Recent = current.Recent
	if record.Organization == nil {
		record.Organization = make(map[string]WorkspaceOrganization)
	}
	record.Organization[target.owner] = org
	if err := s.drafts.write(record); err != nil {
		return nil, err
	}
	saved, err := s.drafts.read()
	actual := saved.Organization[target.owner]
	if err != nil || !org.equal(actual) {
		return nil, errWorkspaceUnconfirmed
	}
	if s.draftTarget() != target {
		return nil, errDisconnected
	}
	actual.Recent = nil
	return &actual, nil
}
