package mobile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDocumentPickerResults(t *testing.T) {
	p := documentPicker{done: make(chan int, 1)}
	cache := t.TempDir()
	overlap := func() {
		t.Helper()
		_, err := p.save(cache, "other.txt", func(string) error {
			t.Fatal("started a second download during export")
			return nil
		}, nil)
		if !errors.Is(err, errDialog) {
			t.Fatal("did not reject overlapping export")
		}
	}
	write := func(path string) error {
		overlap()
		return os.WriteFile(path, []byte("reviewed"), 0600)
	}
	for _, tc := range []struct {
		status int
		saved  bool
		code   string
	}{{0, false, ""}, {1, true, ""}, {-1, false, "share/write"}, {-2, false, "share/dialog"}} {
		saved, err := p.save(cache, "行程🗺.txt", write, func(path string) bool {
			overlap()
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "reviewed" || filepath.Base(path) != "行程🗺.txt" {
				t.Fatal("picker did not receive the reviewed file")
			}
			p.done <- tc.status
			return true
		})
		if saved != tc.saved || (tc.code == "") != (err == nil) || (err != nil && err.Error() != tc.code) {
			t.Fatalf("unexpected result %t %v for native status %d", saved, err, tc.status)
		}
		if files, err := os.ReadDir(cache); err != nil || len(files) != 0 {
			t.Fatal("temporary files left after export")
		}
	}
	if _, err := p.save(cache, "test.txt", write, func(string) bool { return false }); !errors.Is(err, errDialog) {
		t.Fatal("failed presentation should return a dialog error")
	}
	if files, err := os.ReadDir(cache); err != nil || len(files) != 0 {
		t.Fatal("temporary files left after picker failed to open")
	}
}

func TestExportAfterInterruptedPicker(t *testing.T) {
	cache := t.TempDir()
	dir := filepath.Join(cache, exportDirectory)
	stale := filepath.Join(dir, "stale.zip")
	other := filepath.Join(cache, exportDirectory+"-unrelated")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{stale, other} {
		if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p := documentPicker{done: make(chan int, 1)}
	failed := errors.New("source read failure")
	_, err := p.save(cache, "partial.zip", func(path string) error {
		if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("previous process's staging file retained")
		}
		if err := os.WriteFile(path, []byte("partial"), 0600); err != nil {
			t.Fatal(err)
		}
		return failed
	}, nil)
	if !errors.Is(err, failed) {
		t.Fatal("a failed download should not present the picker")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("partial file left after failed download")
	}
	if data, err := os.ReadFile(other); err != nil || string(data) != "old" {
		t.Fatal("unrelated app cache modified")
	}
	for _, name := range []string{"", ".", "..", "../test", "/test", "a/b", "a\\b", "a\x00b"} {
		if _, err := p.save(cache, name, nil, nil); !errors.Is(err, errDialog) {
			t.Fatalf("unexpected path accepted: %q", name)
		}
	}
}
