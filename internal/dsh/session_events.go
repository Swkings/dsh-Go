package dsh

import (
	"context"
	"errors"
	"time"
)

// WatchSessions observes the existing $events stream even with no open chat.
// Read the list after each ready to cover changes before registration.
func (c *Client) WatchSessions(ctx context.Context, emit func(Event)) error {
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	for {
		m, err := c.link(ctx)
		if err != nil {
			return err
		}
		err = m.watchSessions(ctx, emit)
		if !errors.Is(err, errDisconnected) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (m *mux) watchSessions(ctx context.Context, emit func(Event)) error {
	id := uuid()
	sub := &subscription{sessions: true, ctx: ctx, queue: make(chan delivery, 32)}
	m.mu.Lock()
	m.streams[id] = sub
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.streams, id)
		m.mu.Unlock()
	}()
	emit(Event{Type: "ready"})
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-m.done:
			return m.err
		case item := <-sub.queue:
			if item.host != nil {
				emit(*item.host)
			}
		}
	}
}
