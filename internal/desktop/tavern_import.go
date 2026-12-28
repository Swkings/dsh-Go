package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/Swkings/dsh-Go/internal/tavern"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Only the platform that created a private staging directory can remove it.
// Desktop picker paths belong to the user and never have a release callback.
type TavernPicker func(ctx context.Context, kind string) (path, name string, release func(), err error)

type tavernImports struct {
	pick     TavernPicker
	mu       sync.Mutex
	id       string
	release  func()
	deepSeek *deepSeekSelection
}

func (p *tavernImports) read(ctx context.Context, kind, label, pattern string) (string, []byte, error) {
	var path, name string
	var err error
	if p.pick == nil {
		path, err = application.Get().Dialog.OpenFile().CanChooseFiles(true).AddFilter(label, pattern).PromptForSingleSelection()
		name = filepath.Base(path)
	} else {
		var release func()
		path, name, release, err = p.pick(ctx, kind)
		if release != nil {
			defer release()
		}
	}
	if err != nil || path == "" {
		return "", nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if p.pick != nil {
			err = errors.New("share/read")
		}
		return "", nil, err
	}
	return name, data, ctx.Err()
}

func (p *tavernImports) discard() {
	if p.release != nil {
		p.release()
	}
	p.id, p.release, p.deepSeek = "", nil, nil
}

func (p *tavernImports) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.discard()
}

// Confirmation reopens and hashes the same ZIP, so retain only the successful
// preview until it is replaced, consumed, or the document is closed.
func (p *tavernImports) preview(ctx context.Context, lib *tavern.Library) (*tavern.MigrationPreview, error) {
	if !p.mu.TryLock() {
		return nil, errors.New("share/dialog")
	}
	defer p.mu.Unlock()
	p.discard()
	path, _, release, err := p.pick(ctx, "backup")
	if err != nil || path == "" {
		return nil, err
	}
	preview, err := lib.Preview(ctx, path)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		release()
		return nil, err
	}
	p.id, p.release = preview.ID, release
	return &preview, nil
}

func (p *tavernImports) confirm(
	ctx context.Context, lib *tavern.Library, id string, enableBindings, includeHistory bool,
) error {
	if !p.mu.TryLock() {
		return errors.New("share/dialog")
	}
	defer p.mu.Unlock()
	if id == "" || p.id != id {
		return errors.New("tavern/migration-changed")
	}
	defer p.discard()
	return lib.ConfirmMigrationWithHistory(ctx, id, enableBindings, includeHistory)
}
