package desktop

import (
	"context"
	"errors"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func (s *Service) TeamBoard(ctx context.Context, root string) (*dsh.TeamBoard, error) {
	c, err := s.active()
	if err != nil {
		return nil, err
	}
	board, err := c.TeamBoard(ctx, root)
	return board, publicFailure(err)
}

func (s *Service) SetTeamEnabled(ctx context.Context, root string, enabled bool) error {
	c, err := s.active()
	if err != nil {
		return err
	}
	return publicFailure(c.SetTeamEnabled(ctx, root, enabled))
}

func (s *Service) watchTeam(id string, args map[string]any) error {
	root, _ := args["rootSessionId"].(string)
	if root == "" {
		return errors.New("agentTeams/missing-root")
	}
	key := "tool:" + id
	return s.subscribe(key, false, func(c *dsh.Client, st *stream) error {
		return c.WatchTeam(st.ctx, root, func(board *dsh.TeamBoard) {
			if st.ctx.Err() == nil {
				s.emit(key, map[string]any{"value": board})
			}
		})
	}, func(err error) {
		frame := map[string]any{"done": true}
		if err != nil {
			frame["error"] = publicFailure(err).Error()
		}
		s.emit(key, frame)
	})
}

func (s *Service) TeamInbox(ctx context.Context, root string) (dsh.TeamInbox, error) {
	c, err := s.active()
	if err != nil {
		return dsh.TeamInbox{}, err
	}
	inbox, err := c.TeamInbox(ctx, root)
	return inbox, publicFailure(err)
}
