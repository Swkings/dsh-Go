package desktop

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/Swkings/dsh-Go/internal/live2d"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type modelRoom struct {
	mu     sync.Mutex
	stage  *live2d.Stage
	closed bool
}

func (room *modelRoom) retire() {
	if room.stage != nil {
		room.stage.Close()
		room.stage = nil
	}
}

func (room *modelRoom) shutdown() {
	room.mu.Lock()
	defer room.mu.Unlock()
	room.closed = true
	room.retire()
}

func (s *Service) modelPaths(cardID string) (string, string, error) {
	var base string
	if mobilePlatform {
		base = application.Mobile.StoragePath()
	} else if dir, err := os.UserConfigDir(); err == nil {
		base = filepath.Join(dir, "dsh-go")
	}
	if base == "" {
		return "", "", errors.New("live2d/storage")
	}
	companion := filepath.Join(base, "companion", "live2d")
	if cardID == "" {
		return companion, companion, nil
	}
	dir, err := s.tavern.ModelDirectory(cardID)
	if err != nil {
		return "", "", errors.New("live2d/notInstalled")
	}
	return dir, companion, nil
}

func packInfo(pack *live2d.Pack) map[string]any {
	if pack == nil {
		return map[string]any{"installed": false, "revision": ""}
	}
	return map[string]any{"installed": true, "revision": pack.Revision, "name": pack.Name, "author": pack.Author,
		"license": pack.License, "source": pack.Source, "problem": pack.Problem}
}

// A revision identifies the model the user reviewed. A stage ticket identifies
// just one open frame, so a late close cannot retire its replacement.
func (s *Service) Live2D(ctx context.Context, action, cardID, ticket string) (map[string]any, error) {
	var source string
	if action == "import" {
		app := application.Get()
		var err error
		source, err = app.Dialog.OpenFile().CanChooseFiles(true).SetTitle(s.native().ImportPack).
			AddFilter("ZIP", "*.zip").AttachToWindow(app.Window.Current()).PromptForSingleSelection()
		if err != nil {
			return nil, errors.New("live2d/storage")
		}
		if source == "" {
			return map[string]any{"cancelled": true}, nil
		}
	}

	room := &s.models
	room.mu.Lock()
	defer room.mu.Unlock()
	if action == "close" {
		if room.stage != nil && room.stage.Ticket == ticket {
			room.retire()
		}
		return nil, nil
	}
	if room.closed || ctx.Err() != nil {
		return nil, errors.New("live2d/cancelled")
	}
	root, companion, err := s.modelPaths(cardID)
	if err != nil {
		return nil, err
	}
	if action == "open" {
		files, pack, err := live2d.Open(root)
		if err != nil {
			return nil, err
		}
		if pack.Revision != ticket || ctx.Err() != nil {
			if c, ok := files.(io.Closer); ok {
				c.Close()
			}
			return nil, errors.New("live2d/stale")
		}
		room.retire()
		room.stage, err = live2d.Serve(files, cardID != "")
		if err != nil {
			return nil, err
		}
		out := packInfo(pack)
		out["url"] = room.stage.URL
		out["ticket"] = room.stage.Ticket
		return out, nil
	}

	pack, err := live2d.Inspect(root)
	if err != nil {
		return nil, err
	}
	if action == "info" {
		return packInfo(pack), nil
	}
	if (pack == nil && ticket != "") || (pack != nil && pack.Revision != ticket) {
		return nil, errors.New("live2d/stale")
	}
	switch action {
	case "import":
		room.retire()
		next, err := live2d.Install(ctx, root, source, companion)
		if err != nil {
			return nil, err
		}
		return packInfo(next), nil
	case "remove":
		if pack == nil {
			return nil, errors.New("live2d/notInstalled")
		}
		room.retire()
		if err := live2d.Remove(root); err != nil {
			return nil, err
		}
		return packInfo(nil), nil
	default:
		return nil, errors.New("live2d/unavailable")
	}
}
