package dsh

import (
	"context"
	"errors"
	"time"
)

// Host announcements can contain approval IDs and plugin metadata. A
// coalesced invalidation suffices, and never blocks a pending chat approval.
func (m *mux) invalidatePlugins(wake *chan struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if *wake != nil {
		close(*wake)
		*wake = nil
	}
}

func (c *Client) WatchCordis(ctx context.Context, changed func()) error {
	if !c.canManageCordis() {
		return errCordisUnsupported
	}
	return c.watchPluginEvents(ctx, changed, true)
}

func (c *Client) WatchHostPlugins(ctx context.Context, changed func()) error {
	return c.watchPluginEvents(ctx, changed, false)
}

func (c *Client) watchPluginEvents(ctx context.Context, changed func(), cordis bool) error {
	unavailable := errPluginsUnavailable
	if cordis {
		unavailable = errCordisUnavailable
	}
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	for {
		m, err := c.link(ctx)
		if err != nil {
			return unavailable
		}
		events := &m.pluginsWake
		if cordis {
			events = &m.cordisWake
		}
		for {
			m.mu.Lock()
			if *events == nil {
				*events = make(chan struct{})
			}
			wake := *events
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
			return unavailable
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}
