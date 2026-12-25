package dsh

import (
	"context"
	"slices"
)

// Each page is read against the same upper bound even if the Host is
// appending new records. Page boundaries can overlap the requested range.
func (c *Client) fillSnapshot(ctx context.Context, id string, last int64, snapshot object) error {
	through, ok := integer(snapshot["cursor"])
	records, valid := snapshot["records"].([]any)
	if !ok || !valid {
		return errProtocol
	}
	if through <= last {
		return nil
	}
	before := through + 1
	if len(records) > 0 {
		if before, ok = integer(obj(obj(records[0])["event"])["seq"]); !ok || before > through {
			return errProtocol
		}
	}
	if before <= last+1 {
		return nil
	}
	var back []any
	for before > last+1 {
		page, err := c.Call(ctx, "session/page", object{"request": object{
			"address": c.address(id), "throughSeq": through, "beforeSeq": before, "maxMessages": 500,
		}})
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		end := before
		for _, record := range slices.Backward(list(obj(page)["records"])) {
			seq, ok := integer(obj(obj(record)["event"])["seq"])
			if !ok {
				return errProtocol
			}
			if seq >= end || seq <= last {
				continue
			}
			if seq != before-1 {
				return errGap
			}
			back = append(back, record)
			before = seq
		}
		if before == end || before > last+1 && obj(page)["hasMore"] != true {
			return errGap
		}
	}
	slices.Reverse(back)
	snapshot["records"] = append(back, records...)
	snapshot["hasMore"] = true
	return nil
}
