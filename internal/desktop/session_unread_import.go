package desktop

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/privacy"
)

var (
	errUnreadFile        = errors.New("unread-import/invalid-file")
	errUnreadUnconfirmed = errors.New("unread-import/unconfirmed")
)

type LegacyUnread struct {
	PreviewID string `json:"previewId"`
	Unread    int    `json:"unread"`
}

type pendingUnread struct {
	id    string
	marks map[string]int64
}

// The first inventory in Go seeds a fresh baseline. Restore only unread
// rows this hides. Never raise a read time, replace a view, or move the
// baseline for future conversations. Confirmation has no fallback baseline.
func hiddenUnread(rows []dsh.Session, current, old savedSessionSeen) map[string]int64 {
	marks := make(map[string]int64)
	if current.Baseline == nil {
		return marks
	}
	for _, row := range rows {
		id := row.SessionID
		if row.Running || row.Blank || row.Origin == "subagent" || row.Origin == "side" || row.UpdatedAt > *current.Baseline {
			continue
		}
		if _, viewed := current.Seen[id]; viewed || privacy.UnsafeLabel(id) {
			continue
		}
		at, ok := old.Seen[id]
		if !ok {
			if old.Baseline == nil {
				continue
			}
			at = *old.Baseline
		}
		if at < row.UpdatedAt {
			marks[id] = at
		}
	}
	return marks
}

func (s *Service) PreviewLegacyUnread(ctx context.Context, scope string) (*LegacyUnread, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	target := s.draftScope
	c, err := s.activeLocked()
	if err != nil || scope == "" || scope != target.key {
		s.mu.Unlock()
		return nil, errDisconnected
	}
	key := legacyHostPreference(target.owner, "drawer.seen")
	if key == "" {
		s.mu.Unlock()
		return nil, errDrawerUnavailable
	}
	plan := new(pendingUnread)
	s.unreadPlan = plan
	s.mu.Unlock()

	data, err := s.pickPreferences(ctx, errUnreadFile)
	if err != nil || data == nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if target != s.draftTarget() {
		return nil, errDisconnected
	}
	raw, err := preferenceValue(data, key, errUnreadFile)
	var old savedSessionSeen
	if err != nil || json.Unmarshal(raw, &old) != nil || old.Baseline == nil || old.Seen == nil {
		return nil, errUnreadFile
	}
	rows, err := c.Sessions(ctx)
	if err != nil {
		return nil, errDrawerList
	}
	page, err := s.LoadSessionSeen()
	if err != nil {
		return nil, err
	}
	marks := hiddenUnread(rows, savedSessionSeen{Baseline: page.Baseline, Seen: page.Seen}, old)
	s.mu.Lock()
	defer s.mu.Unlock()
	if target != s.draftScope {
		return nil, errDisconnected
	}
	if s.unreadPlan != plan {
		return nil, errDrawerExpired
	}
	result := &LegacyUnread{Unread: len(marks)}
	if result.Unread != 0 {
		plan.id, plan.marks = rand.Text(), marks
		result.PreviewID = plan.id
	}
	return result, nil
}

func (s *Service) ApplyLegacyUnread(ctx context.Context, scope, previewID string) (map[string]int64, error) {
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
	plan := s.unreadPlan
	if previewID == "" || plan == nil || plan.id != previewID {
		s.mu.Unlock()
		return nil, errDrawerExpired
	}
	plan.id = ""
	s.mu.Unlock()

	rows, err := c.Sessions(ctx)
	if err != nil {
		return nil, errDrawerList
	}
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	record, err := s.drafts.read()
	if err != nil {
		return nil, err
	}
	current := record.Seen[target.owner]
	marks := hiddenUnread(rows, current, savedSessionSeen{Seen: plan.marks})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if target != s.draftScope {
		s.mu.Unlock()
		return nil, errDisconnected
	}
	if plan != s.unreadPlan || len(marks) != len(plan.marks) {
		s.mu.Unlock()
		return nil, errDrawerExpired
	}
	s.unreadPlan = nil
	s.mu.Unlock()

	if current.Seen == nil {
		current.Seen = marks
	} else {
		maps.Copy(current.Seen, marks)
	}
	record.Seen[target.owner] = current
	if err := s.drafts.write(record); err != nil {
		return nil, err
	}
	saved, err := s.drafts.read()
	actual := saved.Seen[target.owner]
	if err != nil || actual.Baseline == nil || *actual.Baseline != *current.Baseline || !maps.Equal(actual.Seen, current.Seen) {
		return nil, errUnreadUnconfirmed
	}
	if target != s.draftTarget() {
		return nil, errDisconnected
	}
	return marks, nil
}
