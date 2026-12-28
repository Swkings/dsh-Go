package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func (s *Service) MCPSettings(ctx context.Context, connection string) (dsh.MCPSettings, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.MCPSettings, error) {
		return c.MCPSettings(ctx)
	})
}

func (s *Service) CreateMCPServer(ctx context.Context, connection string, revision int64, name, address string) (dsh.MCPSettings, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.MCPSettings, error) {
		return c.CreateMCPServer(ctx, revision, name, address)
	})
}

func (s *Service) SetMCPServerEnabled(ctx context.Context, connection string, revision int64, name string, enabled bool) (dsh.MCPSettings, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.MCPSettings, error) {
		return c.SetMCPServerEnabled(ctx, revision, name, enabled)
	})
}

func (s *Service) RemoveMCPServer(ctx context.Context, connection string, revision int64, name string) (dsh.MCPSettings, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.MCPSettings, error) {
		return c.RemoveMCPServer(ctx, revision, name)
	})
}

func (s *Service) ProbeMCPServer(ctx context.Context, connection, name string) (dsh.MCPProbe, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.MCPProbe, error) {
		return c.ProbeMCPServer(ctx, name)
	})
}

func (s *Service) RestartMCPServer(ctx context.Context, connection, name string) error {
	_, err := connectedCall(ctx, s, connection, func(c *dsh.Client) (*struct{}, error) {
		return &struct{}{}, c.RestartMCPServer(ctx, name)
	})
	return err
}
