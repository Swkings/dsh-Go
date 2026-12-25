package dsh

import (
	"context"
	"errors"
)

var errPromptCut = errors.New("session/prompt-cut-unavailable")

// The prompt is delivered through inbox splices and turn/step setup. Including
// those records could leave the child with a running turn or a duplicate prompt.
func promptCut(records []any, seq int64) (int64, error) {
	for i := len(records) - 1; i >= 0; i-- {
		e := obj(obj(records[i])["event"])
		n, ok := integer(e["seq"])
		if !ok || n != seq {
			return 0, errPromptCut
		}
		if i == len(records)-1 {
			if e["type"] != "user/message" || obj(obj(e["data"])["source"])["kind"] != "user" {
				return 0, errPromptCut
			}
		} else {
			switch e["type"] {
			case "agent/inbox/spliced", "turn/start", "step/start", "system/message":
			default:
				return seq, nil
			}
		}
		seq--
	}
	return 0, errPromptCut
}

func (c *Client) ForkBeforePrompt(ctx context.Context, id string, seq int64) (ForkOutcome, error) {
	if c.route(id).parent != "" {
		return ForkOutcome{}, errPromptCut
	}
	page, err := c.Call(ctx, "session/page", object{"request": object{
		"address": c.address(id), "throughSeq": seq, "turnWindow": object{"minMessages": 4, "minTurns": 2},
	}})
	if err != nil {
		return ForkOutcome{}, err
	}
	cut, err := promptCut(list(obj(page)["records"]), seq)
	if err != nil {
		return ForkOutcome{}, err
	}
	return c.fork(ctx, id, &cut, false)
}
