package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func (s *Service) Fork(ctx context.Context, id string, atSeq *int64) (dsh.ForkOutcome, error) {
	c, err := s.active()
	if err != nil {
		return dsh.ForkOutcome{}, err
	}
	result, err := c.Fork(ctx, id, atSeq)
	return result, publicFailure(err)
}

func (s *Service) ForkPrompt(ctx context.Context, id, scope string, seq int64) (dsh.ForkOutcome, error) {
	c, target, err := s.chatTarget(id)
	if err != nil || scope != target.key {
		return dsh.ForkOutcome{}, errDisconnected
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(target.ctx, cancel)
	defer stop()
	result, err := c.ForkBeforePrompt(ctx, id, seq)
	if target.ctx.Err() != nil {
		return dsh.ForkOutcome{}, errDisconnected
	}
	return result, publicFailure(err)
}
