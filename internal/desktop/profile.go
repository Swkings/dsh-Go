package desktop

import (
	"context"
	"errors"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/share"
	"github.com/google/uuid"
)

type ProfilePreview struct {
	ID      string              `json:"id"`
	Changes []dsh.ProfileChange `json:"changes"`
	Skipped int                 `json:"skipped"`
}

// Revisions and the exact values to write stay with the originating connection.
// The WebView can select rows but cannot submit a replacement value.
type pendingProfile struct {
	id   string
	plan *dsh.ProfilePlan
	file *openedProfile
}

var errProfileStale = errors.New("profile/stale")

func (s *Service) PreviewProfile(ctx context.Context, text string) (*ProfilePreview, error) {
	s.mu.Lock()
	c, err := s.activeLocked()
	review := &pendingProfile{}
	s.profile = review
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	input, err := share.DecodeProfile([]byte(text))
	if err != nil {
		return nil, err
	}
	return s.previewProfile(ctx, c, review, input)
}

func (s *Service) previewProfile(ctx context.Context, c *dsh.Client, review *pendingProfile, input *share.Profile) (*ProfilePreview, error) {
	plan, err := c.PreviewProfile(ctx, input)
	if err != nil {
		return nil, publicFailure(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.profile != review || !s.currentProfile(review.file) {
		return nil, errProfileStale
	}
	review.id, review.plan = uuid.NewString(), plan
	return &ProfilePreview{ID: review.id, Changes: plan.Changes, Skipped: plan.Skipped}, nil
}

func (s *Service) ApplyProfile(ctx context.Context, id string, selected []string) ([]dsh.ProfileResult, error) {
	s.mu.Lock()
	review, c := s.profile, s.client
	if review == nil || review.plan == nil || review.id != id || !s.currentProfile(review.file) {
		s.mu.Unlock()
		return nil, errProfileStale
	}
	s.profile = nil
	s.mu.Unlock()
	result, err := c.ApplyProfile(ctx, review.plan, selected)
	return result, publicFailure(err)
}
