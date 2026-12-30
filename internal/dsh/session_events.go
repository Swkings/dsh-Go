package dsh

import (
	"context"
	"errors"
	"maps"
	"time"
)

const attentionDelay = 800 * time.Millisecond

func attentionKind(e Event) string {
	if e.Type == "approval" {
		return "approval"
	}
	for _, q := range e.Questions {
		if obj(obj(q)["intent"])["kind"] == "plan-review" {
			return "plan"
		}
	}
	return "question"
}

// WatchSessions observes the existing $events stream even with no open chat.
// Read the list after each ready to cover changes before registration.
// Each attention event replaces the previous per-session markers, including
// an empty snapshot after resolution or when this connection is lost.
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
	emit(Event{Type: "ready", Scope: m.listScope})
	pending, changed, due := m.sessionAttention()
	if len(pending) > 0 {
		emit(Event{Type: "attention", Pending: pending})
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-m.done:
			if len(pending) > 0 {
				emit(Event{Type: "attention"})
			}
			return m.err
		case item := <-sub.queue:
			if item.host != nil {
				emit(*item.host)
			}
			continue
		case <-changed:
		case <-due:
		}
		previous := pending
		pending, changed, due = m.sessionAttention()
		if !maps.Equal(previous, pending) {
			emit(Event{Type: "attention", Pending: pending})
		}
	}
}

// Wake every list observer without ever queueing an approval payload or
// waiting for the sidebar to drain before the chat can receive a request.
func (m *mux) notifyAttentionLocked() {
	if m.attentionWake != nil {
		close(m.attentionWake)
		m.attentionWake = nil
	}
}

func (m *mux) sessionAttention() (map[string]string, <-chan struct{}, <-chan time.Time) {
	var pending map[string]string
	changed, due := m.visibleRequests(func(_ string, r pendingRequest) {
		if pending == nil {
			pending = make(map[string]string)
		}
		if prior := pending[r.SessionID]; prior == "" || prior == "question" || r.attention == "approval" {
			pending[r.SessionID] = r.attention
		}
	})
	return pending, changed, due
}

// A snapshot and its invalidation signal must refer to the same pending set.
// The sidebar groups by session, but alerts need individual occurrences.
func (m *mux) visibleRequests(visit func(string, pendingRequest)) (<-chan struct{}, <-chan time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.attentionWake == nil {
		m.attentionWake = make(chan struct{})
	}
	now := time.Now()
	var next time.Time
	for id, r := range m.pending {
		if r.visibleAt.After(now) {
			if next.IsZero() || r.visibleAt.Before(next) {
				next = r.visibleAt
			}
			continue
		}
		visit(id, r)
	}
	var due <-chan time.Time
	if !next.IsZero() {
		due = time.After(time.Until(next))
	}
	return m.attentionWake, due
}
