package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func (s *Service) ReadNativePanels(ctx context.Context, connection, locale string) (dsh.NativePanels, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.NativePanels, error) { return c.ReadNativePanels(ctx, locale) })
}

func (s *Service) ReadNativePanel(ctx context.Context, connection, locale, revision string) (dsh.NativePanelView, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.NativePanelView, error) { return c.ReadNativePanel(ctx, locale, revision) })
}

func (s *Service) InvokeNativePanelCopy(ctx context.Context, connection, locale, revision, ticket string) (dsh.NativeCopyPreview, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.NativeCopyPreview, error) {
		return c.InvokeNativePanelCopy(ctx, locale, revision, ticket)
	})
}

func (s *Service) ReadSessionPanels(ctx context.Context, id, scope, locale string) (dsh.NativePanels, error) {
	return readChatPanel(ctx, s, id, scope, func(ctx context.Context, c *dsh.Client) (*dsh.NativePanels, error) {
		return c.ReadSessionPanels(ctx, id, scope, locale)
	})
}

func (s *Service) ReadSessionPanel(ctx context.Context, id, scope, locale, revision string) (dsh.NativePanelView, error) {
	return readChatPanel(ctx, s, id, scope, func(ctx context.Context, c *dsh.Client) (*dsh.NativePanelView, error) {
		return c.ReadSessionPanel(ctx, id, scope, locale, revision)
	})
}

func readChatPanel[T any](ctx context.Context, s *Service, id, scope string, read func(context.Context, *dsh.Client) (*T, error)) (T, error) {
	var zero T
	c, target, err := s.chatTarget(id)
	if err != nil || target.key != scope {
		return zero, errDisconnected
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(target.ctx, cancel)
	defer stop()
	result, err := read(ctx, c)
	if target.ctx.Err() != nil {
		return zero, errDisconnected
	}
	if err != nil {
		return zero, err
	}
	return *result, nil
}
