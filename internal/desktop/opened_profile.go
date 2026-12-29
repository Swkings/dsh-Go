package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/mobile"
)

type openedProfile struct {
	id   string
	file *mobile.OpenedFile
}

func (s *Service) holdOpenedProfile(id string, generation uint64, file *mobile.OpenedFile) (*OpenedShare, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.activeLocked(); err != nil {
		return nil, err
	}
	if generation != s.connectionGeneration || !file.Current() {
		return nil, errProfileStale
	}
	s.openedProfile = &openedProfile{id, file}
	return &OpenedShare{Profile: true}, nil
}

// The caller holds s.mu. A manually selected profile has no system grant.
func (s *Service) currentProfile(source *openedProfile) bool {
	return source == nil || source == s.openedProfile && source.file.Current()
}

func (s *Service) PreviewOpenedProfile(ctx context.Context, id string) (*ProfilePreview, error) {
	s.mu.Lock()
	source := s.openedProfile
	if source == nil || source.id != id || !s.currentProfile(source) {
		s.mu.Unlock()
		return nil, errProfileStale
	}
	review := &pendingProfile{file: source}
	s.profile = review
	client := s.client
	s.mu.Unlock()
	return s.previewProfile(ctx, client, review, source.file.Profile)
}

func (s *Service) DiscardOpenedProfile(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if source := s.openedProfile; source != nil && source.id == id {
		if s.profile != nil && s.profile.file == source {
			s.profile = nil
		}
		s.openedProfile = nil
	}
}
