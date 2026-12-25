package dsh

import (
	"context"
	"errors"
	"time"
)

func (c *Client) Watch(ctx context.Context, id string, emit func(Event)) error {
	return c.WatchFrom(ctx, id, -1, emit)
}

// WatchFrom recovers durable history from a fresh snapshot on every follow.
// In-flight tool state and approval ownership always come from the new stream.
func (c *Client) WatchFrom(ctx context.Context, id string, cursor int64, emit func(Event)) error {
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	send := func(e Event) { e.SessionID = id; emit(e) }
	failures := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		send(Event{Type: "reset"})
		request := object{
			"address": c.address(id), "assistantStream": true, "maxMessages": 500,
			"turnWindow": object{"minMessages": 50, "minTurns": 2},
		}
		t := transcript{emit: send, subagent: obj(request["address"])["kind"] == "subagent"}
		follow, stop := context.WithCancel(ctx)
		if !t.subagent {
			t.approvals.pet = &petApprovalTrace{client: c, ctx: follow, seen: make(map[string]bool)}
		}
		err := c.stream(ctx, "session/follow", object{"request": request}, nil, id, func(d delivery) error {
			live := t.opened && d.host == nil
			if !t.opened && cursor >= 0 && obj(d.item)["type"] == "snapshot" {
				if err := c.fillSnapshot(ctx, id, cursor, obj(d.item)); err != nil {
					return err
				}
			}
			if err := t.apply(d); err != nil {
				return err
			}
			if t.opened {
				cursor = t.seq
			}
			// A valid post-snapshot frame breaks a streak of resyncs.
			// Replayed approvals alone do not prove the follow is healthy.
			if live {
				failures = 0
			}
			return nil
		})
		stop()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if remote, ok := errors.AsType[*RemoteError](err); ok && remote.Code == "session/agent-busy" && obj(request["address"])["kind"] == "session" {
			if _, readErr := c.Sessions(ctx); readErr == nil && c.route(id).parent != "" {
				continue
			}
		}
		if err == nil {
			err = errDisconnected
		}
		if !errors.Is(err, errDisconnected) && !errors.Is(err, errGap) {
			return err
		}
		failures++
		if failures >= 6 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond << (failures - 1)):
		}
	}
}
