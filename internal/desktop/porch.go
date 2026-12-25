package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/social"
	"github.com/Swkings/dsh-Go/internal/vault"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func newPorch() social.Porch {
	return social.Porch{
		Store:      vault.Record("companion-porch-v1"),
		ReadInvite: func() (string, bool) { return application.Get().Clipboard.Text() },
		CopyInvite: copyLink,
	}
}

func (s *Service) Porch(ctx context.Context, action string, input map[string]any) (map[string]any, error) {
	return s.porch.RunWithAuthor(ctx, action, input, s.workshop.WithAuthor)
}
