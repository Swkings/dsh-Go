package dsh

import "context"

// SetSessionsPinned returns the number of changes confirmed by this Host.
// Pinning puts the last item first, so process the selection bottom-up.
// Individual failures do not roll back the preceding operations.
func (c *Client) SetSessionsPinned(ctx context.Context, ids []string, pinned bool) int {
	m := c.signalMux()
	if m == nil {
		return 0
	}
	method := "workspace/unpinSession"
	if pinned {
		method = "workspace/pinSession"
	}
	current := func() bool {
		return ctx.Err() == nil && c.life.Err() == nil && c.signalMux() == m
	}
	confirmed := 0
	for i, id := range ids {
		if !current() {
			break
		}
		if pinned {
			id = ids[len(ids)-i-1]
		}
		value, err := c.Call(ctx, method, object{"request": object{"sessionId": id}})
		if err == nil && current() && pinConfirmed(obj(value), id, pinned) {
			confirmed++
		}
	}
	return confirmed
}

func pinConfirmed(value object, id string, expected bool) bool {
	ids, ok := value["pinnedSessionIds"].([]any)
	if !ok {
		return false
	}
	found := false
	for _, entry := range ids {
		candidate := str(entry)
		if candidate == "" {
			return false
		}
		if candidate == id {
			found = true
		}
	}
	return found == expected
}
