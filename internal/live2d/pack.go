package live2d

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	MaxPackBytes = 400 << 20
	maxPackFiles = 4000
	maxJSONBytes = 8 << 20
	// Same pin as companionRuntimeDigest in companion_pack.dart. A character
	// pack never supplies its own expected digest.
	runtimePin = "20e4e35ce1de09bd9017197363a96afdb4d9fc045d574fb669ebf21b4bc92e81"
)

var (
	errNotPack      = errors.New("live2d/notAPack")
	errUnsafe       = errors.New("live2d/unsafePath")
	errTooLarge     = errors.New("live2d/tooLarge")
	errForbidden    = errors.New("live2d/forbiddenFile")
	errRuntime      = errors.New("live2d/runtimeMismatch")
	errNoRuntime    = errors.New("live2d/noRuntime")
	errNoModel      = errors.New("live2d/noModel")
	errLegacy       = errors.New("live2d/legacyModel")
	errModel        = errors.New("live2d/invalidModel")
	errMoc          = errors.New("live2d/unsupportedMoc")
	errStorage      = errors.New("live2d/storage")
	errNotInstalled = errors.New("live2d/notInstalled")
	errCancelled    = errors.New("live2d/cancelled")
)

type Pack struct {
	Name     string `json:"name"`
	Author   string `json:"author"`
	License  string `json:"license"`
	Source   string `json:"source"`
	Revision string `json:"revision"`
	Problem  string `json:"problem,omitempty"`
}

func Inspect(root string) (*Pack, error) {
	dir, err := activePack(root)
	if err == errNotInstalled {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	pack, err := validatePack(context.Background(), dir, runtimePin)
	if damaged(err) {
		return damagedPack(dir, err)
	}
	if err != nil {
		return nil, err
	}
	return &pack.info, nil
}

func damaged(err error) bool {
	switch err {
	case errRuntime, errNoRuntime, errModel, errMoc, errNoModel, errForbidden, errTooLarge:
		return true
	}
	return false
}

// Open exposes only the checked runtime and the character's indexed data.
// The caller closes the filesystem after retiring its local server.
func Open(root string) (fs.FS, *Pack, error) {
	pack, err := openPack(root, runtimePin)
	if err != nil {
		return nil, nil, err
	}
	return pack, &pack.info, nil
}

func activePack(root string) (*os.Root, error) {
	home, err := openHome(root, false)
	if err != nil {
		return nil, err
	}
	defer home.Close()
	return openDirectory(home, "pack")
}

func openPack(root, pin string) (*packFS, error) {
	dir, err := activePack(root)
	if err != nil {
		return nil, err
	}
	pack, err := validatePack(context.Background(), dir, pin)
	if err != nil {
		dir.Close()
		return nil, err
	}
	return pack, nil
}

func openDirectory(root *os.Root, name string) (*os.Root, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errNotInstalled
	}
	if err != nil {
		return nil, errStorage
	}
	if !info.IsDir() {
		return nil, errUnsafe
	}
	dir, err := root.OpenRoot(name)
	if err != nil {
		return nil, errStorage
	}
	return dir, nil
}

func openHome(root string, create bool) (*os.Root, error) {
	if create && os.MkdirAll(root, 0700) != nil {
		return nil, errStorage
	}
	info, err := os.Lstat(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errNotInstalled
	}
	if err != nil {
		return nil, errStorage
	}
	if !info.IsDir() {
		return nil, errUnsafe
	}
	home, err := os.OpenRoot(root)
	if err != nil {
		return nil, errStorage
	}
	// A process exit between the two renames must not lose the active pack.
	if _, err := home.Lstat("pack"); errors.Is(err, fs.ErrNotExist) {
		if old, err := home.Lstat("pack.previous"); err == nil && old.IsDir() {
			if home.Rename("pack.previous", "pack") != nil {
				home.Close()
				return nil, errStorage
			}
		}
	}
	if err := recoverSwap(home); err != nil {
		home.Close()
		return nil, err
	}
	return home, nil
}

func Remove(root string) error {
	home, err := openHome(root, false)
	if err == errNotInstalled {
		return nil
	}
	if err != nil {
		return err
	}
	defer home.Close()
	if _, err := removablePack(home); err != nil {
		return err
	}
	for _, name := range []string{"pack.staging", "pack.previous", "pack"} {
		if home.RemoveAll(name) != nil {
			return errStorage
		}
	}
	return nil
}

func Install(ctx context.Context, root, sourceZIP, companionRoot string) (*Pack, error) {
	return install(ctx, root, sourceZIP, companionRoot, runtimePin)
}

func install(ctx context.Context, root, sourceZIP, companionRoot, pin string) (*Pack, error) {
	return installPack(ctx, root, sourceZIP, companionRoot, pin, nil)
}

func installPack(ctx context.Context, root, sourceZIP, companionRoot, pin string, keep *Pack) (*Pack, error) {
	if ctx.Err() != nil {
		return nil, errCancelled
	}
	home, err := openHome(root, true)
	if err != nil {
		return nil, err
	}
	defer home.Close()
	if home.RemoveAll("pack.staging") != nil || home.Mkdir("pack.staging", 0700) != nil {
		return nil, errStorage
	}
	defer home.RemoveAll("pack.staging")
	stage, err := openDirectory(home, "pack.staging")
	if err != nil {
		return nil, err
	}
	info, err := prepare(ctx, stage, sourceZIP, root, companionRoot, pin)
	closeErr := stage.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, errStorage
	}
	old, err := removablePack(home)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, errCancelled
	}
	if keep != nil {
		if !old {
			return nil, errStale
		}
		if err := promote(home, keep, ""); err != nil {
			return nil, err
		}
		return info, nil
	}
	if old && (home.RemoveAll("pack.previous") != nil || home.Rename("pack", "pack.previous") != nil) {
		return nil, errStorage
	}
	if home.Rename("pack.staging", "pack") != nil {
		if old {
			_ = home.Rename("pack.previous", "pack")
		}
		return nil, errStorage
	}
	_ = home.RemoveAll("pack.previous")
	return info, nil
}

func prepare(ctx context.Context, stage *os.Root, source, root, companion, pin string) (*Pack, error) {
	provided, err := unpack(ctx, stage, source)
	if err != nil {
		return nil, err
	}
	if !provided {
		err = copyRuntime(ctx, stage, root, pin)
		if (err == errNoRuntime || err == errRuntime) && companion != "" && filepath.Clean(companion) != filepath.Clean(root) {
			err = copyRuntime(ctx, stage, companion, pin)
			if err == errRuntime {
				return nil, errNoRuntime
			}
		}
		if err != nil {
			return nil, err
		}
	}
	checked, err := validatePack(ctx, stage, pin)
	if err != nil {
		return nil, err
	}
	return &checked.info, nil
}
