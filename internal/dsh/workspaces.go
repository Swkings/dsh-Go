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

// A one-shot check must never treat a delta or a closed stream as a full list.
func (c *Client) workspaceBaseline(ctx context.Context, visit func(string, object) error) error {
	done := errors.New("workspace baseline received")
	err := c.stream(ctx, "workspace/follow", nil, nil, "", func(d delivery) error {
		frame := obj(d.item)
		items, ok := obj(frame["value"])["items"].([]any)
		if !ok || (frame["type"] != "baseline" && frame["type"] != "replace") {
			return errProtocol
		}
		for _, item := range items {
			row := obj(item)
			id := str(row["workspaceId"])
			if id == "" {
				return errProtocol
			}
			if err := visit(id, row); err != nil {
				return err
			}
		}
		return done
	})
	if err == done {
		return nil
	}
	if err == nil {
		return errProtocol
	}
	return err
}

func (c *Client) WorkspaceIDs(ctx context.Context) (map[string]bool, error) {
	ids := make(map[string]bool)
	err := c.workspaceBaseline(ctx, func(id string, _ object) error {
		ids[id] = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ids, nil
}
