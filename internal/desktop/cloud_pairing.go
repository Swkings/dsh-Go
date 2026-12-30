package desktop

import (
	"context"
	"strings"

	"github.com/Swkings/dsh-Go/internal/remote/account"
)

func (s *Service) CloudResolvePairing(ctx context.Context, server, name, text string) (account.PairingPreview, error) {
	if err := s.cloudSignInReady(); err != nil {
		return account.PairingPreview{}, err
	}
	return s.cloud.ResolvePairing(ctx, server, strings.TrimSpace(name), text)
}

func (s *Service) CloudClaimPairing(ctx context.Context, id, fingerprint string) (account.PairingCode, error) {
	if err := s.cloudSignInReady(); err != nil {
		return account.PairingCode{}, err
	}
	return s.cloud.ClaimPairing(ctx, id, fingerprint)
}

func (s *Service) CloudPollPairing(ctx context.Context, id string) (account.PairingProgress, error) {
	return s.cloud.PollPairing(ctx, id)
}

func (s *Service) CloudCancelPairing(id string) error {
	if id == "" {
		return nil
	}
	return s.cloud.CancelPairing(id)
}
