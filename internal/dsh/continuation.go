package dsh

import (
	"context"
	"errors"
	"sync/atomic"
	"time"
)

var ErrContinuationExpired = errors.New("session/continuation-expired")

// Each offer lives in a single control stream on the mux that issued it.
type Continuation struct {
	Seq       int64
	client    *Client
	sessionID string
	live      context.Context
	mux       *mux
	revoked   atomic.Bool
}

func (o *Continuation) Continue(ctx context.Context) error {
	if o.revoked.Load() || o.live.Err() != nil {
		return ErrContinuationExpired
	}
	select {
	case <-o.mux.done:
		return ErrContinuationExpired
	default:
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(o.live, cancel)
	defer stop()
	// An empty queue prompt is a Host retry. The normal prompt helper rejects
	// empty content and can redirect a child to a different endpoint.
	value, err := o.client.Call(ctx, "session/prompt", object{"request": object{
		"sessionId": o.sessionID, "requestId": uuid(), "mode": "queue", "content": []any{},
	}})
	if _, ok := errors.AsType[*RemoteError](err); ok {
		return err
	}
	if err != nil || obj(value)["accepted"] != true {
		return errors.New("session/continuation-unknown")
	}
	return nil
}

// WatchPanels shares a single control stream and cold-session read across
// the retry offer, timeline and usage. Each projection advances independently.
func (c *Client) WatchPanels(ctx context.Context, id string, emit func(*Continuation), timeline func(map[string]any), usage func(map[string]int64)) {
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	m, err := c.link(ctx)
	if err != nil {
		return
	}
	delay := time.Second
	for {
		err = c.panelStream(ctx, m, id, emit, timeline, usage)
		emit(nil)
		timeline(nil)
		usage(nil)
		problem, ok := errors.AsType[*RemoteError](err)
		if !ok {
			return
		}
		switch problem.Code {
		case "RPC_TIMEOUT", "gateway/timeout", "gateway/internal", "gateway/unavailable":
		default:
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-m.done:
			return
		case <-time.After(delay):
			delay = min(16*time.Second, 2*delay)
		}
	}
}

const continuationKey = "conversationContinuation"

func panelDelta(frame object, key string) (any, bool) {
	if changes, ok := frame["changes"].([]any); ok {
		for _, item := range changes {
			change := obj(item)
			if change["key"] == key {
				return change["val"], true
			}
		}
		return nil, false
	}
	return frame["value"], frame["key"] == key
}

func (c *Client) panelStream(ctx context.Context, m *mux, id string, emit func(*Continuation), timeline func(map[string]any), usage func(map[string]int64)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	updates := make(chan object)
	ended := make(chan error, 1)
	go func() {
		ended <- c.Subscribe(ctx, "session/control", nil, func(v any) {
			select {
			case updates <- obj(v):
			case <-ctx.Done():
			}
		})
	}()
	var seed <-chan object
	var stopSeed context.CancelFunc
	var baseline bool
	var current *Continuation
	var stats usagePanel
	seen, timelineSeq := int64(-1), int64(-1)
	set := func(v any) {
		// A revocation blocks a new invocation, but may itself be the
		// result of an accepted request whose HTTP reply is still in flight.
		if current != nil {
			current.revoked.Store(true)
			current = nil
		}
		if n, ok := integer(v); ok && n >= 0 {
			current = &Continuation{Seq: n, client: c, sessionID: id, live: ctx, mux: m}
		}
		emit(current)
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-m.done:
			return errDisconnected
		case err := <-ended:
			return err
		case frame := <-updates:
			if frame["type"] == "baseline" {
				if stopSeed != nil {
					stopSeed()
					seed = nil
				}
				baseline = true
				projection := obj(obj(obj(frame["value"])["projections"])[id])
				stats = usagePanel{}
				stats.merge(projection)
				usage(stats.view())
				seen, timelineSeq = -1, -1
				if projection == nil {
					// Cold sessions are absent from the resident baseline. A
					// delayed HTTP seed must not block later deltas or resets.
					set(nil)
					timeline(nil)
					seed, stopSeed = c.continuationSeed(ctx, id)
				} else {
					seen, _ = integer(projection["asOfSeq"])
					timelineSeq = seen
					timeline(obj(obj(projection["values"])["timeline"]))
					set(obj(projection["values"])[continuationKey])
				}
				continue
			}
			if !baseline || frame["sessionId"] != id {
				continue
			}
			n, ok := integer(frame["seq"])
			if !ok {
				continue
			}
			if stats.delta(frame, n) {
				usage(stats.view())
			}
			if v, changed := panelDelta(frame, "timeline"); changed && n > timelineSeq {
				timelineSeq = n
				timeline(obj(v))
			}
			if v, changed := panelDelta(frame, continuationKey); changed && n > seen {
				seen = n
				set(v)
			}
		case projection := <-seed:
			seed = nil
			stopSeed()
			n, ok := integer(projection["asOfSeq"])
			if ok && stats.merge(projection) {
				usage(stats.view())
			}
			if ok && n > timelineSeq {
				timelineSeq = n
				timeline(obj(obj(projection["values"])["timeline"]))
			}
			if ok && n > seen {
				seen = n
				set(obj(projection["values"])[continuationKey])
			}
		}
	}
}

func (c *Client) continuationSeed(ctx context.Context, id string) (<-chan object, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	seed := make(chan object, 1)
	go func() {
		value, _ := c.Call(ctx, "session/projections", object{"request": object{"sessionId": id}})
		seed <- obj(value)
	}()
	return seed, cancel
}
