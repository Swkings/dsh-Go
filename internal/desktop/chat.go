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

func (s *Service) CanDelete(ctx context.Context) (bool, error) {
	c, err := s.active()
	if err != nil {
		return false, err
	}
	return c.CanDelete(ctx)
}

func (s *Service) Delete(ctx context.Context, id string) error {
	c, err := s.active()
	if err != nil {
		return err
	}
	return c.Delete(ctx, id)
}

func (s *Service) Send(ctx context.Context, id, text, requestID string, images []dsh.Image) error {
	c, err := s.active()
	if err != nil {
		return err
	}
	return c.PromptWithImages(ctx, id, text, requestID, images)
}

func (s *Service) Cancel(ctx context.Context, id string) error {
	c, err := s.active()
	if err != nil {
		return err
	}
	return c.Cancel(ctx, id)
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
