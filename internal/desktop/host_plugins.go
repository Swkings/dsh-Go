package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func (s *Service) ReadHostPlugins(ctx context.Context, connection string, bundles bool) (dsh.HostPlugins, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.HostPlugins, error) { return c.ReadHostPlugins(ctx, bundles) })
}

func (s *Service) SetHostPlugin(ctx context.Context, connection string, bundles bool, revision string, enabled bool) (dsh.HostPlugins, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.HostPlugins, error) { return c.SetHostPlugin(ctx, bundles, revision, enabled) })
}
