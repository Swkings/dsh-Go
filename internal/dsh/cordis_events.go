package dsh

import (
	"context"
	"errors"
	"time"
)

// Host announcements can contain approval IDs and plugin metadata. A
// coalesced invalidation suffices, and never blocks a pending chat approval.
func (m *mux) invalidateCordis() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cordisWake != nil {
		close(m.cordisWake)
		m.cordisWake = nil
	}
}

func (c *Client) WatchCordis(ctx context.Context, changed func()) error {
	if !c.canManageCordis() {
		return errCordisUnsupported
	}
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	for {
		m, err := c.link(ctx)
		if err != nil {
			return errCordisUnavailable
		}
		for {
			m.mu.Lock()
			if m.cordisWake == nil {
				m.cordisWake = make(chan struct{})
			}
			wake := m.cordisWake
			m.mu.Unlock()
			// Include the first ready frame and any subsequent reconnect.
			changed()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-wake:
				continue
			case <-m.done:
			}
			break
		}
		if !errors.Is(m.err, errDisconnected) {
			return errCordisUnavailable
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}
