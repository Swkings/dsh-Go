package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/mobile"
)

func (s *Service) HasMobileEngine() bool { return s.engine != nil || mobile.Available() }

func (s *Service) MobileEngine(ctx context.Context, action string) (map[string]any, error) {
	return s.engine.Command(ctx, action)
}

func (s *Service) ConnectMobile(ctx context.Context) (string, error) {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	base, token, err := s.engine.Credentials(ctx)
	if err != nil {
		return "", err
	}
	c, err := dsh.Login(ctx, base, token)
	if err != nil {
		return "", err
	}
	s.replace(c, nil, "mobile")
	return "手机 DSH", nil
}
