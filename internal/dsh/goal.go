package dsh

import (
	"context"
	"errors"
	"time"
)

// Goal reads activation and the durable revision together. Older Hosts may
// expose only the projection, in which case activation is unknown.
func (c *Client) Goal(ctx context.Context, id string) (map[string]any, error) {
	if id == "" {
		return nil, errProtocol
	}
	v, err := c.Call(ctx, "goals/get", object{"agentId": id})
	if EndpointAbsent(err, "goals/get") {
		projections, readErr := c.Call(ctx, "session/projections", object{"request": object{"sessionId": id}})
		if readErr != nil {
			return nil, readErr
		}
		projection, present := obj(obj(projections)["values"])["goal"]
		if !present {
			return nil, err
		}
		if projection == nil {
			return nil, nil
		}
		state := obj(projection)
		goal := obj(state["goal"])
		if goal == nil {
			return nil, errProtocol
		}
		goal["roundsStarted"] = state["roundsStarted"]
		delete(goal, "activation")
		v, err = goal, nil
	}
	if err != nil || v == nil {
		return nil, err
	}
	goal := obj(v)
	_, rev := integer(goal["revision"])
	_, text := goal["objective"].(string)
	if str(goal["id"]) == "" || !rev || !text {
		return nil, errProtocol
	}
	switch goal["phase"] {
	case "active", "paused", "blocked", "complete":
		return goal, nil
	}
	return nil, errProtocol
}

// WatchGoal invalidates a single goal. A baseline closes the gap between
// an initial goals/get and opening the stream, including after reconnect.
// No other session's projection crosses the WebView boundary.
func (c *Client) WatchGoal(ctx context.Context, id string, changed func()) error {
	if id == "" {
		return errProtocol
	}
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	for {
		baseline := false
		seen := int64(-1)
		err := c.stream(ctx, "session/control", nil, nil, id, func(item delivery) error {
			frame := obj(item.item)
			switch {
			case frame["type"] == "baseline":
				baseline = true
				projection := obj(obj(obj(frame["value"])["projections"])[id])
				seen = -1
				if seq, ok := integer(projection["asOfSeq"]); ok {
					seen = seq
				}
			case !baseline:
				return nil
			case item.host != nil:
				// A turn boundary can arm/disarm without changing the goal revision.
			case frame["sessionId"] == id:
				seq, ok := integer(frame["seq"])
				if _, goal := panelDelta(frame, "goal"); !goal || !ok || seq <= seen {
					return nil
				}
				seen = seq
			default:
				return nil
			}
			changed()
			return nil
		})
		if !baseline || !errors.Is(err, errDisconnected) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}
