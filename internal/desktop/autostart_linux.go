//go:build linux && !android

package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func desktopLoginItem(set *bool) (LoginItem, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return LoginItem{}, errLoginItem
	}
	exe, err := os.Executable()
	if err != nil {
		return LoginItem{}, errLoginItem
	}
	return linuxLoginItem(filepath.Join(config, "autostart", "io.github.swkings.dshgo.desktop"), exe, set)
}

// Desktop entries decode string escapes before splitting Exec and expanding
// field codes. A shell-quoted path would not survive those two steps.
var escapeExec = strings.NewReplacer(
	"\\", "\\\\\\\\", "\"", "\\\\\"", "$", "\\\\$", "\x60", "\\\\\x60", "%", "%%",
)

func linuxLoginItem(path, exe string, set *bool) (LoginItem, error) {
	if strings.ContainsAny(exe, "\r\n") {
		return LoginItem{}, errLoginItem
	}
	command := "\"" + escapeExec.Replace(exe) + "\" --minimized"
	state := LoginItem{Supported: true}
	info, err := os.Lstat(path)
	exists := err == nil
	if exists {
		if !info.Mode().IsRegular() {
			return state, errLoginConflict
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return state, errLoginItem
		}
		// The old Flutter client and other installations own their own
		// registrations. Never scan or delete entries by executable name.
		owned, hidden := false, false
		for line := range strings.Lines(string(data)) {
			key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
			switch key {
			case "Exec":
				if command != value || owned {
					return state, errLoginConflict
				}
				owned = true
			case "Hidden":
				hidden = hidden || value == "true"
			case "X-GNOME-Autostart-enabled":
				hidden = hidden || value == "false"
			}
		}
		if !owned {
			return state, errLoginConflict
		}
		state.On = !hidden
	} else if !errors.Is(err, os.ErrNotExist) {
		return state, errLoginItem
	}
	if set == nil || state.On == *set {
		return state, nil
	}
	if *set {
		if os.MkdirAll(filepath.Dir(path), 0700) != nil {
			return state, errLoginItem
		}
		entry := "[Desktop Entry]\nType=Application\nName=DSH Go (Wails)\nExec=" + command + "\nTerminal=false\nX-GNOME-Autostart-enabled=true\n"
		temp, err := os.CreateTemp(filepath.Dir(path), ".login-*")
		if err != nil {
			return state, errLoginItem
		}
		defer os.Remove(temp.Name())
		_, err = temp.WriteString(entry)
		if temp.Close() != nil || err != nil {
			return state, errLoginItem
		}
		if exists {
			err = os.Rename(temp.Name(), path)
		} else {
			err = os.Link(temp.Name(), path)
		}
		if err != nil {
			return state, errLoginItem
		}
	} else if os.Remove(path) != nil {
		return state, errLoginItem
	}
	return linuxLoginItem(path, exe, nil)
}
