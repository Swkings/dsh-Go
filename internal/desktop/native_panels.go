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
