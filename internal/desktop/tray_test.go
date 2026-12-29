package desktop

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCloseToTrayPreference(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("AppData", dir)
	s := &Service{}
	if on, err := s.DesktopCloseToTray(); err != nil || on != nil {
		t.Fatal("tray exposed without an installed handler")
	}
	if _, err := s.SetDesktopCloseToTray(true); err == nil {
		t.Fatal("persisted an unsupported tray setting")
	}
	s.UpdateTray = func(NativeLabels) {}
	if on, err := s.DesktopCloseToTray(); err != nil || on == nil || !*on {
		t.Fatal("expected default hide behavior")
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Fatal("loading defaults wrote the configuration")
	}
	for _, want := range []bool{false, true} {
		if on, err := s.SetDesktopCloseToTray(want); err != nil || on != want {
			t.Fatal("readback", err)
		}
		restarted := &Service{UpdateTray: s.UpdateTray}
		if on, err := restarted.DesktopCloseToTray(); err != nil || on == nil || *on != want {
			t.Fatal("preference not restored on restart", err)
		}
	}
}

func TestCloseToTrayInaccessible(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("AppData", dir)
	base, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(base, "dsh-go", "close-to-tray"), 0700); err != nil {
		t.Fatal(err)
	}
	s := &Service{UpdateTray: func(NativeLabels) {}}
	if on, err := s.DesktopCloseToTray(); err == nil || err.Error() != "tray/preference" || on != nil {
		t.Fatal("missing stable read failure")
	}
	if _, err := s.SetDesktopCloseToTray(false); err == nil || err.Error() != "tray/preference" {
		t.Fatal("missing stable write failure")
	}
}
