package desktop

import (
	"context"
	"strings"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func (a *chatAlerts) clicked(key string) {
	a.mu.Lock()
	a.click = key
	ready := a.listening
	a.mu.Unlock()
	if ready {
		a.emit("chat:alert-click", nil)
	}
}

// Cold starts can precede the Wails event listener. The native callback only
// wakes the window; both paths drain the same one-shot slot.
func (s *Service) TakeChatAlertClick() string {
	a := s.alerts
	if a == nil {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sweepLocked()
	a.listening = true
	key := a.click
	a.click = ""
	return key
}

func (s *Service) CloseChatBanner(connection, key string) {
	a := s.alerts
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	f := a.current
	if f == nil || f.connection != connection {
		return
	}
	if item := f.items[key]; item != nil && item.banner {
		item.banner = false
		if !item.pending() {
			delete(f.items, key)
		}
	}
}

func (s *Service) ResolveChatAlert(ctx context.Context, connection, key string) (string, error) {
	a := s.alerts
	if a == nil || len(key) != 64 {
		return "", nil
	}
	a.mu.Lock()
	f := a.current
	a.mu.Unlock()
	if f == nil || f.connection != connection {
		return "", errDisconnected
	}
	c := s.clientForConnection(connection)
	if c == nil {
		return "", errDisconnected
	}
	rows, err := c.Sessions(ctx)
	if c != s.clientForConnection(connection) {
		return "", errDisconnected
	}
	if err != nil {
		return "", err
	}
	row := alertCandidate(rows, f.owner, key)
	if row.Internal {
		err = c.CheckAlertRoom(ctx, row.SessionID)
		if c != s.clientForConnection(connection) {
			return "", errDisconnected
		}
		if err != nil {
			return "", err
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current != f {
		return "", errDisconnected
	}
	return row.SessionID, nil
}

// A child may have announced a request before its parent list was available.
// Resolve only through the freshly authenticated Host's own parent links.
func alertCandidate(rows []dsh.Session, owner, key string) dsh.Session {
	byID := make(map[string]*dsh.Session, len(rows))
	var row *dsh.Session
	for i := range rows {
		r := &rows[i]
		byID[r.SessionID] = r
		if strings.HasPrefix(key, alertDigest(owner, r.SessionID)) {
			row = r
		}
	}
	for row != nil && row.Origin != "side" {
		if row.Origin != "subagent" {
			return *row
		}
		delete(byID, row.SessionID)
		row = byID[row.ParentSessionID]
	}
	return dsh.Session{}
}
