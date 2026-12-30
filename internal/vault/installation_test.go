package vault

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// These tests exercise the account names and local marker only. No system
// credential service is read, written or cleared.
func TestIOSInstallationLifetime(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "vault-installation")
	marker := filepath.Join(directory, "id")
	var excluded []string
	exclude := func(path string) bool {
		excluded = append(excluded, path)
		_, err := os.Stat(path)
		return err == nil
	}
	const drafts = Record("chat-drafts-v1")
	account := func(i *installation, r Record) string {
		t.Helper()
		key, err := i.account(r, func() string { return root }, exclude)
		if err != nil || key == string(r) || !strings.HasSuffix(key, "."+string(r)) {
			t.Fatal("expected a scoped keychain account", err)
		}
		return key
	}
	var first, upgrade, reinstall installation
	key := account(&first, drafts)
	other := account(&first, Record("computers-v1"))
	if strings.TrimSuffix(other, "computers-v1") != strings.TrimSuffix(key, string(drafts)) {
		t.Fatal("one installation must use one namespace across records")
	}
	if !slices.Equal(excluded, []string{directory, marker}) {
		t.Fatal("backup exclusion must cover the directory and the published marker")
	}
	if account(&upgrade, drafts) != key {
		t.Fatal("same sandbox lost access after relaunch or upgrade")
	}
	if !slices.Equal(excluded, []string{directory, marker, directory, marker}) {
		t.Fatal("existing markers must still be excluded from backups")
	}
	root = t.TempDir()
	if account(&reinstall, drafts) == key {
		t.Fatal("a fresh sandbox reused a previous installation")
	}
}

func TestIOSInstallationFailure(t *testing.T) {
	var scope installation
	const r = Record("computers-v1")
	root := ""
	storage := func() string { return root }
	fail := func(exclude func(string) bool, want error) {
		t.Helper()
		key, err := scope.account(r, storage, exclude)
		if key != "" || !errors.Is(err, want) {
			t.Fatalf("installation failure must not return a usable key: %v", err)
		}
	}
	allow := func(string) bool { return true }
	fail(allow, ErrUnavailable)
	root = t.TempDir()
	deny := func(string) bool { return false }
	fail(deny, ErrUnavailable)
	dir := filepath.Join(root, "vault-installation")
	path := filepath.Join(dir, "id")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created identity before excluding directory")
	}
	fail(func(name string) bool { return name == dir }, ErrUnavailable)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fail(func(name string) bool { return name == dir }, ErrUnavailable)
	key, err := scope.account(r, storage, allow)
	if err != nil || !strings.Contains(key, string(data)) {
		t.Fatal("recovery after a transient failure replaced the identity")
	}
	scope = installation{}
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	fail(allow, ErrInvalid)
	if data, err := os.ReadFile(path); err != nil || string(data) != "broken" {
		t.Fatal("corrupt marker was replaced")
	}
}

func TestIOSInstallationConcurrentFirstUse(t *testing.T) {
	var scope installation
	root := t.TempDir()
	var wg sync.WaitGroup
	keys := make(chan string, 32)
	for range cap(keys) {
		wg.Go(func() {
			key, err := scope.account("computers-v1", func() string { return root }, func(string) bool { return true })
			if err != nil {
				t.Error(err)
			}
			keys <- key
		})
	}
	wg.Wait()
	close(keys)
	first := <-keys
	for key := range keys {
		if first == "" || key != first {
			t.Fatal("racing callers observed different installation identities")
		}
	}
}
