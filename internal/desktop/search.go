package desktop

import (
	"context"
	"errors"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func (s *Service) SearchSessions(ctx context.Context, query string) (dsh.SearchPage, error) {
	empty := dsh.SearchPage{Items: []dsh.SearchHit{}}
	c, err := s.active()
	if err != nil {
		return empty, err
	}
	page, err := c.SearchSessions(ctx, query)
	s.mu.Lock()
	same := c == s.client
	s.mu.Unlock()
	if !same {
		return empty, errDisconnected
	}
	// Error bodies from a provider can quote the query or matching text.
	switch {
	case err == nil:
		return page, nil
	case errors.Is(err, context.DeadlineExceeded):
		return empty, errors.New("dsh/search-timeout")
	case errors.Is(err, context.Canceled), errors.Is(err, dsh.ErrSearchUnavailable):
		return empty, err
	default:
		return empty, errors.New("dsh/search-failed")
	}
}
