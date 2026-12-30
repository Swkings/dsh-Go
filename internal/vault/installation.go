package vault

import (
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/google/uuid"
)

// iOS can retain a Keychain item after removing the app sandbox. Unmarked
// accounts cannot distinguish a previous installation from an upgrade.
type installation struct {
	mu     sync.Mutex
	prefix string
}

func (i *installation) account(r Record, storage func() string, exclude func(string) bool) (string, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.prefix == "" {
		id, err := installationID(storage(), exclude)
		if err != nil {
			return "", err
		}
		i.prefix = "dshgo.install." + id + "."
	}
	return i.prefix + string(r), nil
}

func installationID(root string, exclude func(string) bool) (string, error) {
	if root == "" {
		return "", ErrUnavailable
	}
	dir := filepath.Join(root, "vault-installation")
	if os.MkdirAll(dir, 0700) != nil || !exclude(dir) {
		return "", ErrUnavailable
	}
	path := filepath.Join(dir, "id")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		id, err := uuid.NewRandom()
		if err != nil {
			return "", ErrUnavailable
		}
		data = []byte(id.String())
		if err := saveInstallationID(dir, path, data); err != nil {
			return "", ErrUnavailable
		}
	} else if err != nil {
		return "", ErrUnavailable
	}
	// A damaged marker must never silently replace a working namespace.
	id := string(data)
	if len(id) != 36 || uuid.Validate(id) != nil {
		return "", ErrInvalid
	}
	// File replacement can reset its exclusion attribute. The directory was
	// excluded before creating the temporary file.
	if !exclude(path) {
		return "", ErrUnavailable
	}
	return id, nil
}

func saveInstallationID(dir, path string, data []byte) error {
	f, err := os.CreateTemp(dir, ".id-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
