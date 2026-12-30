package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/gateway"
)

// Guest Agent panels have an id too. Only a saved pairing owns a draft
// scope that can be carried to another authenticated session.
func (s *Service) savedPair(target string) *gateway.Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.tunnel.(*gateway.Session)
	if !ok || s.paired.id != target || s.draftScope.owner != "pair:"+session.ComputerID {
		return nil
	}
	return session
}

func (s *Service) WatchPair(ctx context.Context, target string) error {
	session := s.savedPair(target)
	if session == nil {
		return nil
	}
	select {
	case <-session.Done():
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) ReconnectPair(ctx context.Context, target string) (PairConnection, error) {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	old := s.savedPair(target)
	if old == nil {
		return PairConnection{}, errPairChanged
	}
	select {
	case <-old.Done():
	default:
		return PairConnection{}, errPairChanged
	}
	session, err := s.identity.ReconnectSession(ctx, s.computers, old)
	if err != nil {
		return PairConnection{}, err
	}
	return s.loginPair(ctx, session, true, resumeHost)
}
