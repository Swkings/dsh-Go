package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func (s *Service) TranslationLimits(ctx context.Context, id, scope string) (*dsh.TranslationLimits, error) {
	c, target, err := s.chatTarget(id)
	if err != nil || target.key != scope {
		return nil, errDisconnected
	}
	limits, err := c.TranslationLimits(ctx)
	if target.ctx.Err() != nil {
		return nil, errDisconnected
	}
	return limits, err
}

func (s *Service) TranslateReasoning(ctx context.Context, id, scope, provider, language, text string) (string, error) {
	c, target, err := s.chatTarget(id)
	if err != nil || target.key != scope {
		return "", errDisconnected
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(target.ctx, cancel)
	defer stop()
	translated, err := c.TranslateReasoning(ctx, id, provider, language, text)
	if target.ctx.Err() != nil {
		return "", errDisconnected
	}
	return translated, err
}
