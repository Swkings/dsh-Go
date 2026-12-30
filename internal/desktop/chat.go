package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func (s *Service) Sessions(ctx context.Context) ([]dsh.Session, error) {
	c, err := s.active()
	if err != nil {
		return nil, err
	}
	return c.Sessions(ctx)
}

func (s *Service) Create(ctx context.Context, cwd, workspaceID string) (string, error) {
	c, err := s.active()
	if err != nil {
		return "", err
	}
	return c.Create(ctx, cwd, workspaceID)
}

func (s *Service) Rename(ctx context.Context, id, title string) error {
	c, err := s.active()
	if err != nil {
		return err
	}
	return c.Rename(ctx, id, title)
}

func (s *Service) Send(ctx context.Context, id, text, requestID string, images []dsh.Image) error {
	c, err := s.active()
	if err != nil {
		return err
	}
	err = c.PromptWithImages(ctx, id, text, requestID, images)
	if err != nil {
		c.ReportPromptRefusal(ctx, id, requestID, err)
	}
	return err
}

func (s *Service) Cancel(ctx context.Context, id string) error {
	c, err := s.active()
	if err != nil {
		return err
	}
	return c.Cancel(ctx, id)
}

// A stop from the composer belongs to the followed snapshot. A replacement
// Host can reuse the same session ID, even before the old RPC completes.
func (s *Service) CancelTurn(ctx context.Context, id, scope string) error {
	c, target, err := s.chatTarget(id)
	if err != nil || target.key != scope {
		return errDisconnected
	}
	if !target.running.Load() {
		return nil
	}
	ctx, cancel := commandContext(ctx, target)
	defer cancel()
	if err := staleCommand(ctx, target); err != nil {
		return err
	}
	err = c.Cancel(ctx, id)
	if stale := staleCommand(ctx, target); stale != nil {
		return stale
	}
	return publicFailure(err)
}

func (s *Service) Respond(ctx context.Context, eventID, decision string, answers []dsh.Answer) error {
	c, err := s.active()
	if err != nil {
		return err
	}
	return c.Respond(ctx, eventID, decision, answers)
}

func (s *Service) History(ctx context.Context, id string, beforeSeq int64) (dsh.Page, error) {
	c, target, err := s.chatTarget(id)
	if err != nil {
		return dsh.Page{}, err
	}
	ctx, cancel := commandContext(ctx, target)
	defer cancel()
	return c.HistoryIn(ctx, id, beforeSeq, target.artifactBase)
}
