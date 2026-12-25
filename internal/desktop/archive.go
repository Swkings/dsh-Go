package desktop

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/mobile"
	"github.com/wailsapp/wails/v3/pkg/application"
)

var archiveUnsafe = regexp.MustCompile(`[^A-Za-z0-9_-]`)

func (s *Service) ExportSession(ctx context.Context, sessionID string) (bool, error) {
	c, err := s.active()
	if err != nil {
		return false, err
	}
	name := "dsh-session-" + archiveUnsafe.ReplaceAllString(sessionID, "_") + ".zip"
	if mobilePlatform {
		return mobile.ExportFile(name, func(target string) error {
			_, err := saveArchive(ctx, c, sessionID, target)
			return err
		})
	}
	app := application.Get()
	target, err := app.Dialog.SaveFile().SetFilename(name).AddFilter(s.native().Archive, "*.zip").
		AttachToWindow(app.Window.Current()).PromptForSingleSelection()
	if err != nil {
		return false, errors.New("session-export/dialog-failed")
	}
	if target == "" {
		return false, nil
	}
	return saveArchive(ctx, c, sessionID, target)
}

// The host streams the ZIP, so a successful response can still be truncated.
// Check the central directory before replacing the user's chosen file.
func saveArchive(ctx context.Context, c *dsh.Client, id, target string) (bool, error) {
	writeFailed := errors.New("session-export/write-failed")
	file, err := os.CreateTemp(filepath.Dir(target), ".dsh-session-*")
	if err != nil {
		return false, writeFailed
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := c.SessionArchive(ctx, id, file); err != nil {
		return false, err
	}
	info, err := file.Stat()
	if err != nil {
		return false, writeFailed
	}
	archive, err := zip.NewReader(file, info.Size())
	if err != nil || len(archive.File) == 0 {
		return false, errors.New("session-export/invalid-archive")
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if file.Close() != nil || os.Rename(file.Name(), target) != nil {
		return false, writeFailed
	}
	return true, nil
}
