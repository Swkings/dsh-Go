package dsh

import "context"

// The drawer uses the first log event, including a fork's copied event.
// A fixed cut is cold-safe and never needs to attach to a live Agent.
func (c *Client) SessionCreatedAt(ctx context.Context, id string) int64 {
	page, err := c.Call(ctx, "session/page", object{"request": object{
		"address": c.address(id), "throughSeq": 0, "maxMessages": 1,
	}})
	if err != nil {
		return 0
	}
	for _, item := range list(obj(page)["records"]) {
		event := obj(obj(item)["event"])
		seq, ok := integer(event["seq"])
		if at, valid := integer(event["time"]); ok && seq == 0 && valid && at > 0 {
			return at
		}
	}
	return 0
}
