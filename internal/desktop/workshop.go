package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/Swkings/dsh-Go/internal/mobile"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func workshopDir() (string, error) {
	var dir string
	if mobilePlatform {
		dir = application.Mobile.StoragePath()
	} else if base, err := os.UserConfigDir(); err == nil {
		dir = filepath.Join(base, "dsh-go")
	}
	if dir == "" {
		return "", errors.New("workshop_storage")
	}
	return filepath.Join(dir, "workshop"), nil
}

// Workshop accepts pack identities, never a caller-supplied path or URL.
func (s *Service) Workshop(ctx context.Context, command map[string]any) (map[string]any, error) {
	dir, err := workshopDir()
	if err != nil {
		return nil, err
	}
	switch command["action"] {
	case "authorBrowser":
		const login = "https://github.com/login/device"
		if mobilePlatform {
			application.Mobile.OpenURL(login)
		} else if application.Get().Browser.OpenURL(login) != nil {
			return nil, errors.New("workshop_browser")
		}
		return map[string]any{"ok": true}, nil
	case "import", "export":
		if mobilePlatform && command["action"] == "export" {
			ok, err := mobile.ExportFile("dsh-workshop.zip", func(path string) error {
				return s.workshop.Export(ctx, dir, command, path)
			})
			if err != nil {
				return nil, err
			}
			return map[string]any{"ok": ok, "cancelled": !ok}, nil
		}
		app := application.Get()
		var path string
		var err error
		if command["action"] == "import" {
			path, err = app.Dialog.OpenFile().CanChooseFiles(true).SetTitle(s.native().ImportPack).AddFilter("ZIP", "*.zip").AttachToWindow(app.Window.Current()).PromptForSingleSelection()
		} else {
			path, err = app.Dialog.SaveFile().SetFilename("dsh-workshop.zip").AddFilter(s.native().ExportPack, "*.zip").AttachToWindow(app.Window.Current()).PromptForSingleSelection()
		}
		if err != nil {
			return nil, errors.New("workshop_storage")
		}
		if path == "" {
			return map[string]any{"cancelled": true}, nil
		}
		if command["action"] == "import" {
			return s.workshop.Import(ctx, dir, path)
		}
		if err := s.workshop.Export(ctx, dir, command, path); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	}
	out, err := s.workshop.Run(ctx, dir, command)
	if err == nil && command["action"] == "library" {
		out["canFiles"] = true
	}
	return out, err
}
