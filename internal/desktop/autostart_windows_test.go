package desktop

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Never consult the user's Startup folder. Exercise the shell link format
// with an inert fixture inside the test directory.
func TestWindowsLoginItem(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMP", root)
	t.Setenv("TEMP", root)
	exe := filepath.Join(root, "测试 Wails.exe")
	if err := os.WriteFile(exe, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "Startup")
	path := filepath.Join(dir, "DSH Go (Wails).lnk")
	yes, no := true, false
	check := func(set *bool, on bool) {
		t.Helper()
		got, err := windowsLoginItem(path, exe, set)
		if err != nil || got != (LoginItem{Supported: true, On: on}) {
			t.Fatalf("login item = %+v, %v, expected on=%v", got, err, on)
		}
	}
	check(nil, false)
	check(&no, false)
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("read or idempotent disable created Startup")
	}
	check(&yes, true)
	check(nil, true)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	check(&yes, true)
	for _, set := range []*bool{nil, &yes, &no} {
		if _, err := windowsLoginItem(path, filepath.Join(root, "other.exe"), set); !errors.Is(err, errLoginConflict) {
			t.Fatal("another installation accepted our shortcut", err)
		}
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Fatal("shortcut was modified", err)
	}
	check(&no, false)
	check(nil, false)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("shortcut not removed", err)
	}
}

func TestWindowsLoginItemOccupied(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "DSH Go (Wails).lnk")
	exe := filepath.Join(dir, "dsh-go.exe")
	occupied := func() {
		t.Helper()
		yes, no := true, false
		for _, set := range []*bool{nil, &yes, &no} {
			if _, err := windowsLoginItem(path, exe, set); !errors.Is(err, errLoginConflict) {
				t.Fatal("expected a conflict", err)
			}
		}
	}
	if err := os.WriteFile(path, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	occupied()
	if data, err := os.ReadFile(path); err != nil || string(data) != "unrelated" {
		t.Fatal("unrelated file lost", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	occupied()
}
