package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func (s *Service) ReadAgentPresets(ctx context.Context, connection string) (dsh.AgentPresets, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.AgentPresets, error) { return c.AgentPresets(ctx) })
}

func (s *Service) ReadAgentPreset(ctx context.Context, connection, id string) (string, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*string, error) { return c.AgentPresetContent(ctx, id) })
}

func (s *Service) SetDefaultAgentPreset(ctx context.Context, connection string, revision int64, id string, reset bool) (dsh.AgentPresets, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.AgentPresets, error) {
		return c.SetDefaultAgentPreset(ctx, revision, id, reset)
	})
}
