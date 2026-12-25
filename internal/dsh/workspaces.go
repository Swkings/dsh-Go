package dsh

import (
	"context"
	"errors"
	"time"
)

// Workspace changes are relative to a baseline. After a carrier loss, let
// the host replace the whole view before forwarding any further deltas.
func (c *Client) WatchWorkspaces(ctx context.Context, emit func(any)) error {
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	for {
		ready := false
		err := c.stream(ctx, "workspace/follow", nil, nil, "", func(item delivery) error {
			switch obj(item.item)["type"] {
			case "baseline", "replace":
				ready = true
			}
			if ready {
				emit(item.item)
			}
			return nil
		})
		if !ready || !errors.Is(err, errDisconnected) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}
