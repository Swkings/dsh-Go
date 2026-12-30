package dsh

import (
	"context"
	"errors"
)

// Diagnostics is also an internal creation preset, but its persisted
// conversations never use companion memory.
type roomHint uint8

const (
	unknownRoom roomHint = iota + 1
	fullRoom
)

// CheckSessionRoom uses the exact list result that resolved the alert,
// even if a concurrent sidebar refresh has already installed other routes.
func (c *Client) CheckSessionRoom(ctx context.Context, row Session) error {
	_, err := c.verifyRoom(ctx, row.SessionID, row.room)
	return err
}

// Follow can replay pending requests before the snapshot. Check the owning
// room first, including when a drawer badge points at a child.
func (c *Client) followAddress(ctx context.Context, id string) (object, bool, error) {
	c.mu.Lock()
	address := c.routes[id].address(id)
	for range len(c.routes) {
		parent := c.routes[id].parent
		if parent == "" || c.rooms[id] == fullRoom {
			break
		}
		id = parent
	}
	hint := c.rooms[id]
	c.mu.Unlock()
	verified, err := c.verifyRoom(ctx, id, hint)
	return address, verified, err
}

func (c *Client) verifyRoom(ctx context.Context, id string, hint roomHint) (bool, error) {
	if hint == 0 {
		return false, nil // Ordinary preset or no list for this client yet.
	}
	if hint == unknownRoom {
		// Only the selected cold row needs a non-activating projection read.
		raw, err := c.Call(ctx, "session/projections", object{"request": object{"sessionId": id}})
		if err != nil {
			remote, _ := errors.AsType[*RemoteError](err)
			if EndpointAbsent(err, "session/projections") || remote != nil &&
				(remote.Code == "rpc/method-not-found" || remote.Code == "gateway/method-not-found") {
				return false, nil
			}
			return false, err
		}
		if obj(obj(raw)["values"])["agentPreset"] != fullCompanionPreset {
			return false, nil
		}
	}
	return true, c.CheckAlertRoom(ctx, id)
}

func companionSnapshot(item object) bool {
	values := obj(obj(item["projections"])["values"])
	if preset := str(values["agentPreset"]); preset != "" {
		return preset == fullCompanionPreset
	}
	return obj(item["header"])["agentPreset"] == fullCompanionPreset
}
