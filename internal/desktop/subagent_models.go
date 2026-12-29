package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func (s *Service) ReadSubagentModels(ctx context.Context, connection string, includeCatalog bool) (dsh.SubagentModels, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.SubagentModels, error) {
		return c.ReadSubagentModels(ctx, includeCatalog)
	})
}

func (s *Service) EditSubagentModels(ctx context.Context, connection string, revision int64, kind, provider, model string) (dsh.SubagentModels, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.SubagentModels, error) {
		return c.EditSubagentModels(ctx, revision, kind, dsh.SubagentRoute{Provider: provider, Model: model})
	})
}
