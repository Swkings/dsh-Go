package dsh

import (
	"context"
	"errors"
	"time"
)

// ID identifies a Host request or a durable sessionId@endSeq. Only Request
// belongs to this connection and can address the pending occurrence.
type ChatAlert struct {
	Kind, SessionID, ID, Request, RootID string
	Since                                int64 // Host summary timestamp in milliseconds for running, or zero if unknown.
}

type alertEdge struct {
	kind      string
	row       alertSummary
	requestID string
}

// The mux reader never waits for a history read or a platform notification.
// Only session edges enter this queue. Requests stay in the mux's pending set.
type alertFeed struct {
	wake  chan struct{}
	edges []alertEdge // guarded by mux.mu
}

func (m *mux) alertEdge(edge alertEdge) {
	if edge.row.id == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for feed := range m.alertFeeds {
		feed.edges = append(feed.edges, edge)
		select {
		case feed.wake <- struct{}{}:
		default:
		}
	}
}

// WatchChatAlerts observes all sessions through the existing $events stream,
// including when no session/follow or sidebar subscription is open.
func (c *Client) WatchChatAlerts(ctx context.Context, emit func(ChatAlert)) error {
	return c.watchChatAlerts(ctx, emit, false, nil)
}

// WatchChatActivity includes the same alerts plus running and idle edges for
// public root sessions. A reset retires every running session at once.
// enabled gates extra ancestry reads, not the passive edges from the shared
// stream. Supply the latest preference in a one-slot channel, or nil for on.
func (c *Client) WatchChatActivity(ctx context.Context, enabled <-chan bool, emit func(ChatAlert)) error {
	return c.watchChatAlerts(ctx, emit, true, enabled)
}

func (c *Client) watchChatAlerts(ctx context.Context, emit func(ChatAlert), activity bool, enabled <-chan bool) error {
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	tracker := alertTracker{client: c, emit: emit, sessions: make(map[string]*alertSession),
		preferences: enabled, live: activity && enabled == nil}
	const initial = 250 * time.Millisecond
	delay := initial
	for {
		m, err := c.link(ctx)
		if err == nil {
			delay = initial
			err = tracker.watch(ctx, m, activity)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			emit(ChatAlert{Kind: "reset"})
		}
		// A background watcher has no open view to restart it after a failed
		// dial. Keep using the shared mux, and stop on any Host refusal.
		if !errors.Is(err, errDisconnected) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay = min(2*delay, 10*time.Second)
	}
}

type alertTracker struct {
	client      *Client
	emit        func(ChatAlert)
	sessions    map[string]*alertSession
	seeded      bool
	preferences <-chan bool
	live        bool
}

func (t *alertTracker) watch(ctx context.Context, m *mux, activity bool) error {
	ctx, cancel := context.WithCancel(ctx)
	feed := &alertFeed{wake: make(chan struct{}, 1)}
	feed.wake <- struct{}{}
	m.mu.Lock()
	if m.alertFeeds == nil {
		m.alertFeeds = make(map[*alertFeed]struct{})
	}
	m.alertFeeds[feed] = struct{}{}
	m.mu.Unlock()
	defer func() {
		cancel()
		for _, s := range t.sessions {
			s.read = nil
		}
		m.mu.Lock()
		delete(m.alertFeeds, feed)
		m.mu.Unlock()
	}()

	// Results and cancellation belong to this generation. Only the dedup
	// cursor, last known status and unresolved idle edges survive reconnect.
	g := alertGeneration{alertTracker: t, ctx: ctx, outcomes: make(chan alertOutcome), listed: make(chan []alertSummary)}
	if activity {
		g.runs = make(map[string]chatRun)
	}
	g.refresh()
	var poll <-chan time.Time
	if t.client.paired || t.client.tunnel != nil {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		poll = ticker.C
	}
	waitingForList := true
	var requests map[string]ChatAlert
	var changed <-chan struct{}
	var due <-chan time.Time
	for {
		var rows []alertSummary
		var outcome alertOutcome
		var periodic, listed bool
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-m.done:
			return m.err
		case on, ok := <-t.preferences:
			g.setLive(on, ok)
		case <-feed.wake:
		case <-changed:
		case <-due:
		case <-poll:
			periodic = true
		case rows = <-g.listed:
			listed = true
		case outcome = <-g.outcomes:
		}
		m.mu.Lock()
		edges := feed.edges
		feed.edges = nil
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-m.done:
			return m.err
		default:
		}
		// A result and a newer running/removal edge can become ready together.
		for _, edge := range edges {
			g.apply(edge)
		}
		if listed {
			g.reconcile(rows)
			waitingForList = false
		}
		if periodic && g.dirty == nil {
			g.refresh()
		}
		if g.checkRuns && g.dirty == nil {
			g.lookupRuns()
		}
		requests, changed, due = t.requests(m, requests, waitingForList)
		if outcome.id != "" {
			g.settle(outcome)
		}
	}
}

func (t *alertTracker) requests(m *mux, previous map[string]ChatAlert, waitingForList bool) (map[string]ChatAlert, <-chan struct{}, <-chan time.Time) {
	var current map[string]ChatAlert
	changed, due := m.visibleRequests(func(id string, r pendingRequest) {
		if s := t.sessions[r.SessionID]; s != nil && s.removed {
			return
		}
		if current == nil {
			current = make(map[string]ChatAlert)
		}
		current[id] = ChatAlert{Kind: r.Type, SessionID: r.SessionID, ID: id, Request: r.EventID}
	})
	for id, old := range previous {
		if old.Request != current[id].Request {
			old.Kind = "gone"
			t.emit(old)
		}
	}
	for id, alert := range current {
		if alert.Request != previous[id].Request {
			// Already-pending requests can arrive before the first list. An
			// early child-only key would be impossible to route to its root.
			root, known := t.root(alert.SessionID)
			if waitingForList && !known {
				delete(current, id)
				continue
			}
			alert.RootID = root
			t.emit(alert)
		}
	}
	return current, changed, due
}
