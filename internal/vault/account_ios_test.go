//go:build ios && cgo

package vault

import (
	"errors"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type testKeychain struct {
	application.MobileManager
	root  string
	items map[string]string
}

func (k *testKeychain) StoragePath() string { return k.root }
func (k *testKeychain) SecureGet(key string) (string, bool, error) {
	v, ok := k.items[key]
	return v, ok, nil
}
func (k *testKeychain) SecureSet(key, value string) error {
	k.items[key] = value
	return nil
}
func (k *testKeychain) SecureDelete(key string) error {
	delete(k.items, key)
	return nil
}

func TestIOSVaultAccount(t *testing.T) {
	const record = Record("computers-v1")
	keychain := &testKeychain{items: map[string]string{string(record): "unmarked"}}
	original := application.Mobile
	application.Mobile = keychain
	t.Cleanup(func() {
		application.Mobile = original
		keychainInstallation = installation{}
	})
	keychainInstallation = installation{}
	if _, err := record.Read(); !errors.Is(err, ErrUnavailable) ||
		!errors.Is(record.Write([]byte("blocked")), ErrUnavailable) ||
		!errors.Is(record.Delete(), ErrUnavailable) {
		t.Fatal("operation accepted without an installation")
	}
	keychain.root = t.TempDir()
	if value, err := record.Read(); err != nil || value != nil {
		t.Fatal("unmarked record reached a new installation", err)
	}
	if err := record.Write([]byte("saved")); err != nil {
		t.Fatal(err)
	}
	keychainInstallation = installation{}
	if value, err := record.Read(); err != nil || string(value) != "saved" {
		t.Fatal("existing sandbox lost access after restart", err)
	}
	keychain.root = t.TempDir()
	keychainInstallation = installation{}
	if value, err := record.Read(); err != nil || value != nil {
		t.Fatal("previous installation reached a new sandbox", err)
	}
	if err := record.Write([]byte("new")); err != nil {
		t.Fatal(err)
	}
	if err := record.Delete(); err != nil {
		t.Fatal(err)
	}
	if value, err := record.Read(); err != nil || value != nil {
		t.Fatal("deletion left the current installation's record", err)
	}
	if len(keychain.items) != 2 || keychain.items[string(record)] != "unmarked" {
		t.Fatal("current operation affected a different installation")
	}
}
