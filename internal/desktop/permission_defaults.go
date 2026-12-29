package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func (s *Service) ReadPermissionDefaults(ctx context.Context, connection string) (dsh.PermissionDefaults, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.PermissionDefaults, error) {
		return c.PermissionDefaults(ctx)
	})
}

func (s *Service) SetPermissionDefault(ctx context.Context, connection string, revision int64, value string, reset bool) (dsh.PermissionDefaults, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.PermissionDefaults, error) {
		return c.SetPermissionDefault(ctx, revision, value, reset)
	})
}
