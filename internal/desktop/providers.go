package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func (s *Service) Providers(ctx context.Context, connection string) (dsh.ProviderSettings, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.ProviderSettings, error) {
		return c.Providers(ctx)
	})
}

func (s *Service) CreateProvider(ctx context.Context, connection string, revision int64, draft dsh.ProviderDraft) (dsh.ProviderSettings, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.ProviderSettings, error) {
		return c.CreateProvider(ctx, revision, draft)
	})
}

func (s *Service) DiscoverProvider(ctx context.Context, connection, api, baseURL, key string) (dsh.ProviderDiscovery, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.ProviderDiscovery, error) {
		return c.DiscoverProvider(ctx, api, baseURL, key)
	})
}

func (s *Service) SetProviderKey(ctx context.Context, connection string, revision int64, id, key string) (dsh.ProviderSettings, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.ProviderSettings, error) {
		return c.SetProviderKey(ctx, revision, id, key)
	})
}

func (s *Service) RemoveProviderKey(ctx context.Context, connection string, revision int64, id string) (dsh.ProviderSettings, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.ProviderSettings, error) {
		return c.RemoveProviderKey(ctx, revision, id)
	})
}

func (s *Service) RemoveProvider(ctx context.Context, connection string, revision int64, id string) (dsh.ProviderSettings, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.ProviderSettings, error) {
		return c.RemoveProvider(ctx, revision, id)
	})
}
