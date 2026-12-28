package desktop

import (
	"errors"
	"sync"
)

type LoginItem struct {
	Supported     bool `json:"supported"`
	On            bool `json:"on"`
	NeedsApproval bool `json:"needsApproval"`
}

var (
	errLoginItem     = errors.New("login-item/unavailable")
	errLoginConflict = errors.New("login-item/conflict")
	loginItemMu      sync.Mutex
)

// This controls the desktop client only. Reading it must never start the
// separately managed Agent host or create a registration.
func (s *Service) DesktopAutostart() (LoginItem, error) {
	loginItemMu.Lock()
	defer loginItemMu.Unlock()
	return desktopLoginItem(nil)
}

func (s *Service) SetDesktopAutostart(on bool) (LoginItem, error) {
	loginItemMu.Lock()
	defer loginItemMu.Unlock()
	item, err := desktopLoginItem(&on)
	if err == nil && (!item.Supported || item.On != on && !item.NeedsApproval) {
		return item, errLoginItem
	}
	return item, err
}
