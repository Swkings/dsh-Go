package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

// Never resolve the active Host again halfway through a settings mutation.
// A reply from a previous connection must not populate the new Host's form.
func providerCall[T any](ctx context.Context, s *Service, connection string, call func(*dsh.Client) (*T, error)) (T, error) {
	var zero T
	c := s.clientForConnection(connection)
	if c == nil {
		return zero, errDisconnected
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	result, err := call(c)
	if c != s.clientForConnection(connection) {
		return zero, errDisconnected
	}
	if err != nil {
		return zero, err
	}
	return *result, nil
}

func (s *Service) Providers(ctx context.Context, connection string) (dsh.ProviderSettings, error) {
	return providerCall(ctx, s, connection, func(c *dsh.Client) (*dsh.ProviderSettings, error) {
		return c.Providers(ctx)
	})
}

func (s *Service) CreateProvider(ctx context.Context, connection string, revision int64, draft dsh.ProviderDraft) (dsh.ProviderSettings, error) {
	return providerCall(ctx, s, connection, func(c *dsh.Client) (*dsh.ProviderSettings, error) {
		return c.CreateProvider(ctx, revision, draft)
	})
}

func (s *Service) DiscoverProvider(ctx context.Context, connection, api, baseURL, key string) (dsh.ProviderDiscovery, error) {
	return providerCall(ctx, s, connection, func(c *dsh.Client) (*dsh.ProviderDiscovery, error) {
		return c.DiscoverProvider(ctx, api, baseURL, key)
	})
}

func (s *Service) SetProviderKey(ctx context.Context, connection string, revision int64, id, key string) (dsh.ProviderSettings, error) {
	return providerCall(ctx, s, connection, func(c *dsh.Client) (*dsh.ProviderSettings, error) {
		return c.SetProviderKey(ctx, revision, id, key)
	})
}

func (s *Service) RemoveProviderKey(ctx context.Context, connection string, revision int64, id string) (dsh.ProviderSettings, error) {
	return providerCall(ctx, s, connection, func(c *dsh.Client) (*dsh.ProviderSettings, error) {
		return c.RemoveProviderKey(ctx, revision, id)
	})
}

func (s *Service) RemoveProvider(ctx context.Context, connection string, revision int64, id string) (dsh.ProviderSettings, error) {
	return providerCall(ctx, s, connection, func(c *dsh.Client) (*dsh.ProviderSettings, error) {
		return c.RemoveProvider(ctx, revision, id)
	})
}
