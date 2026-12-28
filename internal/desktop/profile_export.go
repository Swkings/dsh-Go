package desktop

import (
	"context"
	"errors"
	"slices"

	"github.com/Swkings/dsh-Go/internal/share"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type ProfileExport struct {
	Connection string                 `json:"connection"`
	Fields     []share.ProfileSetting `json:"fields"`
}

func (s *Service) ReadProfileExport(ctx context.Context) (*ProfileExport, error) {
	return s.profileExport(ctx, "")
}

func (s *Service) profileExport(ctx context.Context, expected string) (*ProfileExport, error) {
	c, conn, err := s.clientConnection()
	if err != nil {
		return nil, err
	}
	if expected != "" && conn != expected {
		return nil, errProfileStale
	}
	fields, err := c.ProfileSettings(ctx)
	if err != nil {
		return nil, err
	}
	if current, _, _ := s.clientConnection(); current != c {
		return nil, errProfileStale
	}
	return &ProfileExport{conn, fields}, nil
}

// Re-check only the selected values. An unrelated preference change does not
// invalidate the review, but no newer value may silently replace a shown one.
func (s *Service) checkProfileExport(ctx context.Context, selection ProfileExport) error {
	if selection.Connection == "" || len(selection.Fields) == 0 {
		return errProfileStale
	}
	latest, err := s.profileExport(ctx, selection.Connection)
	if err != nil {
		return err
	}
	for _, field := range selection.Fields {
		if !slices.Contains(latest.Fields, field) {
			return errProfileStale
		}
	}
	return nil
}

func (s *Service) ProfileCode(ctx context.Context, selection ProfileExport) (string, error) {
	if err := s.checkProfileExport(ctx, selection); err != nil {
		return "", err
	}
	return share.ProfileCode(selection.Fields)
}

func (s *Service) SaveProfile(ctx context.Context, selection ProfileExport) (bool, error) {
	if err := s.checkProfileExport(ctx, selection); err != nil {
		return false, err
	}
	data, err := share.EncodeProfile(selection.Fields)
	if err != nil {
		return false, err
	}
	const name = "DSH Go Profile.dshgo"
	if s.exportFile != nil {
		return s.exportFile.SaveDocument(name, data)
	}
	app := application.Get()
	path, err := app.Dialog.SaveFile().SetFilename(name).AddFilter("DSH Go", "*.dshgo").
		AttachToWindow(app.Window.Current()).PromptForSingleSelection()
	if err != nil {
		return false, errors.New("share/dialog")
	}
	if path == "" {
		return false, nil
	}
	if _, conn, err := s.clientConnection(); err != nil || conn != selection.Connection {
		return false, errProfileStale
	}
	err = share.WriteFile(path, data)
	return err == nil, err
}
