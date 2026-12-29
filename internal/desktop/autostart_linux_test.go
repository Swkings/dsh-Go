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
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	// This test also runs as the client binary in a Type 2 AppImage.
	if image := os.Getenv("APPIMAGE"); image != "" && exe == filepath.Join(os.Getenv("APPDIR"), "usr/lib/dsh-go/dsh-go") {
		exe = image
	}
	b, e := os.ReadFile(path)
	if e != nil || !strings.Contains(string(b), "Exec=\""+escapeExec.Replace(exe)+"\" --minimized\n") {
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

const type2Header = "\x7fELF\x02\x01\x01\x00AI\x02"

func TestLinuxLoginAppImage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "autostart", "io.github.swkings.dshgo.desktop")
	image := filepath.Join(dir, "DSH Go 100%.AppImage")
	other := filepath.Join(dir, "second.AppImage")
	for _, name := range []string{image, other} {
		if err := os.WriteFile(name, []byte(type2Header), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("APPIMAGE", image)
	binary := func(root string) string {
		return filepath.Join(root, "usr/lib/dsh-go/dsh-go")
	}
	first, next := filepath.Join(dir, ".mount_dsh1"), filepath.Join(dir, ".mount_dsh2")
	for _, root := range []string{first, next} {
		if err := os.MkdirAll(filepath.Dir(binary(root)), 0700); err != nil {
			t.Fatal(err)
		}
	}
	alias := filepath.Join(dir, "alias")
	if err := os.Symlink(first, alias); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APPDIR", alias)
	on, off := true, false
	if state, err := linuxLoginItem(path, binary(first), &on); err != nil || !state.On {
		t.Fatal(state, err)
	}
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), "Exec=\""+escapeExec.Replace(image)+"\" --minimized\n") || strings.Contains(string(b), first) {
		t.Fatal("login item must launch the original image", err)
	}
	t.Setenv("APPDIR", next)
	if state, err := linuxLoginItem(path, binary(next), nil); err != nil || !state.On {
		t.Fatal("fresh mount lost ownership", err)
	}
	for _, foreign := range []string{binary(first), "/usr/lib/dsh-go/dsh-go", binary(next) + "-other"} {
		if _, err := linuxLoginItem(path, foreign, &off); !errors.Is(err, errLoginConflict) {
			t.Fatal("foreign installation took ownership", err)
		}
	}
	t.Setenv("APPIMAGE", other)
	for _, set := range []*bool{nil, &on, &off} {
		if _, err := linuxLoginItem(path, binary(next), set); !errors.Is(err, errLoginConflict) {
			t.Fatal("second image claimed the registration", err)
		}
	}
	t.Setenv("APPIMAGE", image)
	if _, err := linuxLoginItem(path, binary(next), &off); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("login item still present", err)
	}
}

func TestLinuxLoginAppImageContext(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "login.desktop")
	exe := filepath.Join(dir, "usr/lib/dsh-go/dsh-go")
	t.Setenv("APPDIR", dir)
	on := true
	outside := t.TempDir()
	wrong := filepath.Join(outside, "other")
	disabled := filepath.Join(outside, "disabled")
	nested := filepath.Join(dir, "nested")
	if err := os.WriteFile(nested, []byte(type2Header), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(disabled, []byte(type2Header), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wrong, []byte("#!/bin/sh"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"relative", wrong, disabled, nested, outside, filepath.Join(outside, "missing")} {
		t.Setenv("APPIMAGE", bad)
		if _, err := linuxLoginItem(path, exe, &on); !errors.Is(err, errLoginItem) {
			t.Fatal("invalid image accepted", err)
		}
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("invalid environment wrote an entry", err)
	}
	for _, tc := range []struct{ appdir, image, exe string }{
		{dir, "", exe},
		{"/", wrong, "/usr/lib/dsh-go/dsh-go"},
		{"relative", wrong, exe},
		{dir, wrong, "/opt/dsh-go"},
	} {
		t.Setenv("APPDIR", tc.appdir)
		t.Setenv("APPIMAGE", tc.image)
		entry := filepath.Join(t.TempDir(), "login.desktop")
		if _, err := linuxLoginItem(entry, tc.exe, &on); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(entry)
		if err != nil || !strings.Contains(string(b), "Exec=\""+escapeExec.Replace(tc.exe)+"\" --minimized\n") {
			t.Fatal("inherited environment redirected the login item", err)
		}
	}
}
