package desktop

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"reflect"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

var (
	errReplyFile        = errors.New("reply-import/invalid-file")
	errReplyCheck       = errors.New("reply-import/check-failed")
	errReplyOccupied    = errors.New("reply-import/not-empty")
	errReplyUnconfirmed = errors.New("reply-import/unconfirmed")
)

type LegacyReplyVersions struct {
	PreviewID string `json:"previewId"`
	Forks     int    `json:"forks"`
	Skipped   int    `json:"skipped"`
}

type legacyReplyPlan struct {
	id    string
	index ReplyIndex
}

func (s *Service) replyImportTarget(scope string) (*replySession, *dsh.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.activeLocked()
	if err != nil || scope == "" || scope != s.draftScope.key {
		return nil, nil, errDisconnected
	}
	if legacyHostPreference(s.versions.owner, "reply.versions") == "" {
		return nil, nil, errDrawerUnavailable
	}
	return s.versions, c, nil
}

// Called under drafts.mu. A new edit may already be visible in memory even
// if the vault could not save it. Neither copy may be replaced by an import.
func (s *Service) emptyReplyArchive(v *replySession) (draftArchive, error) {
	record, err := s.drafts.read()
	if err != nil {
		return draftArchive{}, err
	}
	if s.replySession() != v {
		return draftArchive{}, errDisconnected
	}
	index := record.Replies[v.owner]
	if len(v.index.Forks) != 0 || len(index.Forks) != 0 || len(index.Recent) != 0 {
		return draftArchive{}, errReplyOccupied
	}
	return record, nil
}

func (s *Service) PreviewLegacyReplyVersions(ctx context.Context, scope string) (*LegacyReplyVersions, error) {
	v, c, err := s.replyImportTarget(scope)
	if err != nil {
		return nil, err
	}
	plan := new(legacyReplyPlan)
	s.drafts.mu.Lock()
	_, err = s.emptyReplyArchive(v)
	if err == nil {
		v.preview = plan
	}
	s.drafts.mu.Unlock()
	if err != nil {
		return nil, err
	}
	var data []byte
	if s.readPrefs != nil {
		data, err = s.readPrefs(ctx)
	} else {
		data, err = openPreferences(errReplyFile)
	}
	if err != nil || data == nil {
		return nil, err
	}
	if v != s.replySession() {
		return nil, errDisconnected
	}
	raw, err := preferenceValue(data, legacyHostPreference(v.owner, "reply.versions"), errReplyFile)
	var candidate ReplyIndex
	if err != nil || json.Unmarshal(raw, &candidate) != nil || candidate.Forks == nil {
		return nil, errReplyFile
	}
	index, err := verifyReplies(ctx, c, candidate)
	if err != nil {
		return nil, err
	}
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	if v != s.replySession() {
		return nil, errDisconnected
	}
	if plan != v.preview {
		return nil, errDrawerExpired
	}
	result := &LegacyReplyVersions{Forks: len(index.Forks), Skipped: len(candidate.Forks) - len(index.Forks)}
	if result.Forks > 0 {
		plan.id, plan.index = rand.Text(), index
		result.PreviewID = plan.id
	}
	return result, nil
}

func verifyReplies(ctx context.Context, c *dsh.Client, candidate ReplyIndex) (ReplyIndex, error) {
	check, err := c.ReplyVerifier(ctx)
	if err != nil {
		return ReplyIndex{}, errReplyCheck
	}
	var verified replySession
	verified.restore(ReplyIndex{})
	for _, f := range candidate.Forks {
		if verified.known[f.ChildSessionID] || f.ParentPromptSeq < 0 {
			continue
		}
		seq, ok, err := check.Match(ctx, f.ParentSessionID, f.ParentPromptSeq, f.ChildSessionID)
		if err != nil {
			return ReplyIndex{}, errReplyCheck
		}
		if !ok || f.ChildPromptSeq != nil && (seq == nil || *seq != *f.ChildPromptSeq) {
			continue
		}
		f.ChildPromptSeq = seq
		verified.add(f)
	}
	for _, id := range candidate.Recent {
		if verified.known[id] {
			verified.index.Recent = append(verified.index.Recent, id)
		}
	}
	return verified.index, nil
}

func (s *Service) ApplyLegacyReplyVersions(ctx context.Context, scope, previewID string) error {
	v, c, err := s.replyImportTarget(scope)
	if err != nil {
		return err
	}
	s.drafts.mu.Lock()
	plan := v.preview
	if previewID == "" || plan == nil || plan.id != previewID {
		s.drafts.mu.Unlock()
		return errDrawerExpired
	}
	plan.id = ""
	s.drafts.mu.Unlock()

	index, err := verifyReplies(ctx, c, plan.index)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(index, plan.index) {
		return errDrawerExpired
	}
	s.drafts.mu.Lock()
	err = s.commitReplyImport(ctx, v, plan)
	s.drafts.mu.Unlock()
	if err == nil && s.emit != nil {
		s.emit("reply-versions", map[string]string{"connection": v.connection})
	}
	return err
}

func (s *Service) commitReplyImport(ctx context.Context, v *replySession, plan *legacyReplyPlan) error {
	record, err := s.emptyReplyArchive(v)
	if err != nil {
		return err
	}
	if v.preview != plan {
		return errDrawerExpired
	}
	v.preview = nil
	if err := ctx.Err(); err != nil {
		return err
	}
	if record.Replies == nil {
		record.Replies = make(map[string]ReplyIndex)
	}
	record.Replies[v.owner] = plan.index
	// Force a fresh read before the next fork even if the write acknowledgement
	// or readback is lost. An old empty cache must never erase a committed import.
	v.known = nil
	if err := s.drafts.write(record); err != nil {
		return err
	}
	saved, err := s.drafts.read()
	if err != nil || !reflect.DeepEqual(saved.Replies[v.owner], plan.index) {
		return errReplyUnconfirmed
	}
	if s.replySession() != v {
		return errDisconnected
	}
	v.restore(plan.index)
	return nil
}
