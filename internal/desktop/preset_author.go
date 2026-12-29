package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func (s *Service) ReadPresetTemplate(ctx context.Context, connection, baseID string, edit bool) (dsh.PresetTemplate, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.PresetTemplate, error) { return c.PresetTemplate(ctx, baseID, edit) })
}

func (s *Service) BuildPresetFiles(ctx context.Context, connection string, draft dsh.PresetDraft, sessionID string) (dsh.PresetFiles, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.PresetFiles, error) { return c.BuildPresetFiles(ctx, draft, sessionID) })
}
