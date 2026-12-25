package dsh

import "context"

// An owner notification follows the same admission policy as the Timeline
// plugin. A missing acknowledgement does not establish that admission failed.
func (c *Client) NotifyTimeline(ctx context.Context, id, text string, running bool) bool {
	if !c.CanEditTimeline() || c.IsSubagent(id) {
		return false
	}
	mode := "queue"
	if running {
		mode = "steer"
	}
	value, err := c.Call(ctx, "session/prompt", object{"request": object{
		"sessionId": id, "mode": mode, "requestId": uuid(),
		"content": []object{{"type": "text", "text": text}},
	}})
	return err == nil && obj(value)["accepted"] == true
}
