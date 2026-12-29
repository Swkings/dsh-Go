package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func (s *Service) CordisInventory(ctx context.Context, connection string) (dsh.CordisPanel, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.CordisPanel, error) {
		return c.CordisInventory(ctx)
	})
}

func (s *Service) StopCordisPlugin(ctx context.Context, connection, revision string) (dsh.CordisPanel, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.CordisPanel, error) {
		return c.StopCordisPlugin(ctx, revision)
	})
}

func (s *Service) RemoveCordisPlugin(ctx context.Context, connection, revision string) (dsh.CordisPanel, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.CordisPanel, error) {
		return c.RemoveCordisPlugin(ctx, revision)
	})
}
