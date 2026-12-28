//go:build linux && !android

package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopLoginItemLinux(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	s := new(Service)
	status, e := s.DesktopAutostart()
	path := filepath.Join(dir, "autostart", "io.github.swkings.dshgo.desktop")
	if e != nil || !status.Supported || status.On {
		t.Fatal(status, e)
	}
	if _, e := os.Stat(filepath.Dir(path)); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("status created a directory")
	}
	if on, e := s.SetDesktopAutostart(true); e != nil || !on.On {
		t.Fatal(on, e)
	}
	b, e := os.ReadFile(path)
	if e != nil || !strings.Contains(string(b), " --minimized\n") {
		t.Fatal("expected minimized login item", e)
	}
	for _, changed := range []string{
		string(b) + "Hidden=true\n",
		strings.Replace(string(b), "Autostart-enabled=true", "Autostart-enabled=false", 1),
	} {
		if e := os.WriteFile(path, []byte(changed), 0600); e != nil {
			t.Fatal(e)
		}
		if state, e := s.DesktopAutostart(); e != nil || state.On {
			t.Fatal(state, e)
		}
		if on, e := s.SetDesktopAutostart(true); e != nil || !on.On {
			t.Fatal(on, e)
		}
	}
	for range 2 {
		if off, e := s.SetDesktopAutostart(false); e != nil || off.On {
			t.Fatal(off, e)
		}
	}
	if _, e := os.Stat(path); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("registration still present")
	}
}

func TestLinuxLoginItemOwnership(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "io.github.swkings.dshgo.desktop")
	old := filepath.Join(dir, "dsh-go.desktop")
	if err := os.WriteFile(old, []byte("legacy"), 0600); err != nil {
		t.Fatal(err)
	}
	exe := "/dir 100%/user's \"$home\"/\x60x\x60/go\\bin"
	yes, no := true, false
	if _, err := linuxLoginItem(path, exe, &yes); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "Exec=\"/dir 100%%/user's \\\\\"\\\\$home\\\\\"/\\\\\x60x\\\\\x60/go\\\\\\\\bin\" --minimized\n") {
		t.Fatal("bad desktop escaping", err)
	}
	for _, requested := range []*bool{nil, &yes, &no} {
		if _, err := linuxLoginItem(path, "/other/exe", requested); !errors.Is(err, errLoginConflict) {
			t.Fatal("different binary was accepted", err)
		}
	}
	if _, err := linuxLoginItem(path, exe, &no); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(old, path); err != nil {
		t.Fatal(err)
	}
	if _, err := linuxLoginItem(path, exe, &yes); !errors.Is(err, errLoginConflict) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(old); err != nil || string(data) != "legacy" {
		t.Fatal("changed the old entry")
	}
	if _, err := linuxLoginItem(path, "/opt/dsh\nBad=1", &yes); !errors.Is(err, errLoginItem) {
		t.Fatal(err)
	}
}
