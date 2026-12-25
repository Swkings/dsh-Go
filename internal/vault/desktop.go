//go:build !android && !ios

package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"

	"github.com/zalando/go-keyring"
)

const service = "io.github.swkings.dshgo"

func (r Record) path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", ErrUnavailable
	}
	return filepath.Join(dir, "dsh-go", string(r)+".bin"), nil
}

// Native keychains have different size limits. Only the fixed-size encryption
// key goes into the keychain, even for a large list of paired computers.
func (r Record) box(create bool) (cipher.AEAD, error) {
	value, err := keyring.Get(service, string(r))
	if errors.Is(err, keyring.ErrNotFound) && create {
		var key [32]byte
		rand.Read(key[:])
		value = base64.StdEncoding.EncodeToString(key[:])
		err = keyring.Set(service, string(r), value)
	}
	if err != nil {
		return nil, ErrUnavailable
	}
	key, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(key) != 32 {
		return nil, ErrInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrInvalid
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (r Record) Read() ([]byte, error) {
	path, err := r.path()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, ErrUnavailable
	}
	box, err := r.box(false)
	if err != nil {
		return nil, err
	}
	plain, err := box.Open(nil, nil, data, []byte(r))
	if err != nil {
		return nil, ErrInvalid
	}
	return plain, nil
}

func (r Record) Write(data []byte) error {
	path, err := r.path()
	if err != nil {
		return err
	}
	_, stat := os.Stat(path)
	box, err := r.box(errors.Is(stat, os.ErrNotExist))
	if err != nil {
		return err
	}
	if os.MkdirAll(filepath.Dir(path), 0700) != nil {
		return ErrUnavailable
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".vault-*")
	if err != nil {
		return ErrUnavailable
	}
	defer os.Remove(file.Name())
	_, err = file.Write(box.Seal(nil, nil, data, []byte(r)))
	if err == nil {
		err = file.Sync()
	}
	if file.Close() != nil || err != nil || os.Rename(file.Name(), path) != nil {
		return ErrUnavailable
	}
	return nil
}

func (r Record) Delete() error {
	path, err := r.path()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrUnavailable
	}
	if err := keyring.Delete(service, string(r)); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return ErrUnavailable
	}
	return nil
}
