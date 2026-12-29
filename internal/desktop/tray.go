package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"github.com/Swkings/dsh-Go/internal/share"
)

var errTrayPreference = errors.New("tray/preference")

func trayPreferencePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", errTrayPreference
	}
	return filepath.Join(dir, "dsh-go", "close-to-tray"), nil
}

// A missing tray has no setting. Do not turn a session without a tray
// into a permanent opt-out when the user next starts on another desktop.
func (s *Service) DesktopCloseToTray() (*bool, error) {
	if s.UpdateTray == nil {
		return nil, nil
	}
	path, err := trayPreferencePath()
	if err != nil {
		return nil, err
	}
	value, err := os.ReadFile(path)
	on := true
	if errors.Is(err, os.ErrNotExist) {
		return &on, nil
	}
	if err != nil || string(value) != "true" && string(value) != "false" {
		return nil, errTrayPreference
	}
	on = string(value) == "true"
	return &on, nil
}

func (s *Service) SetDesktopCloseToTray(on bool) (bool, error) {
	if s.UpdateTray == nil {
		return false, errTrayPreference
	}
	path, err := trayPreferencePath()
	if err != nil || os.MkdirAll(filepath.Dir(path), 0700) != nil ||
		share.WriteFile(path, []byte(strconv.FormatBool(on))) != nil {
		return false, errTrayPreference
	}
	actual, err := s.DesktopCloseToTray()
	if err != nil || *actual != on {
		return false, errTrayPreference
	}
	return on, nil
}
