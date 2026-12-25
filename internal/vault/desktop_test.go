//go:build !android && !ios

package vault

import (
	"bytes"
	"crypto/rand"
	"errors"
	"os"
	"runtime"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestDesktopRecord(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("test uses an isolated XDG_CONFIG_HOME")
	}
	if os.Getenv("DSH_TEST_ISOLATED_KEYRING") != "1" {
		keyring.MockInit()
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	r := Record(rand.Text())
	data := bytes.Repeat([]byte(rand.Text()), 300)
	if err := r.Write(data); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Delete() })
	if got, err := r.Read(); err != nil || !bytes.Equal(got, data) {
		t.Fatal("record did not survive reload", err)
	}
	path, err := r.path()
	if err != nil {
		t.Fatal(err)
	}
	ciphertext, err := os.ReadFile(path)
	if err != nil || bytes.Contains(ciphertext, data[:32]) {
		t.Fatal("record missing or stored as plaintext", err)
	}
	if err := os.WriteFile(path, ciphertext[:10], 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Read(); !errors.Is(err, ErrInvalid) {
		t.Fatal("damaged record should not be accepted", err)
	}
	if err := r.Delete(); err != nil {
		t.Fatal(err)
	}
	if got, err := r.Read(); err != nil || got != nil {
		t.Fatal("deleted record still available", err)
	}
	if _, err := keyring.Get(service, string(r)); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatal("deletion did not remove the native key")
	}
}
