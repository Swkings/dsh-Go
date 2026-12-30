package dsh

import (
	"context"
	"errors"
	"reflect"
)

// A task receipt identifies a Host event, not an authorization. Both showing
// and answering a card require a fresh receipt and the live mux occurrence.
func (c *Client) taskApproval(ctx context.Context, op, store, id, execution string, p object) (object, error) {
	expected, _ := taskNumber(p["expectedTaskRev"])
	decision := str(p["decision"])
	if expected < 1 || op == "respondTaskApproval" && decision != "allowed-once" && decision != "rejected" {
		return nil, errTaskInvalid
	}
	doc, err := c.task(ctx, store, id, execution)
	if err != nil {
		return nil, err
	}
	a := obj(doc["approval"])
	rev, _ := integer(a["taskRev"])
	if doc["state"] != "waiting" || doc["cancelRequested"] != false || doc["originalCreatePresent"] != true || doc["kind"] != p["kind"] ||
		doc["taskRev"] != float64(expected) || rev != expected ||
		str(a["approvalId"]) == "" || !reflect.DeepEqual(a, p["approval"]) {
		return nil, errTaskConflict
	}
	var tool string
	switch {
	case doc["kind"] == notesTask && a["stepKey"] == "writePage":
		tool = "companion.notes.writePage"
	case doc["kind"] == receiptTask && a["stepKey"] == "writeSheet":
		tool = "companion.receipts.writeSheet"
	default:
		return nil, errTaskConflict
	}

	c.mu.Lock()
	m := c.mux
	// A paused approval must still belong to the original live response.
	// Its fresh GET and the latest complete streamed snapshot must agree.
	after := obj(doc["agreement"])["afterExit"]
	if after == "pause" && doc["kind"] == notesTask {
		f := c.foregrounds[str(p["foregroundId"])]
		if f == nil || f.ctx.Err() != nil || !reflect.DeepEqual(f.snapshot, doc) {
			c.mu.Unlock()
			return nil, errTaskConflict
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		defer context.AfterFunc(f.ctx, cancel)()
	} else if after != "continue" || p["foregroundId"] != nil {
		c.mu.Unlock()
		return nil, errTaskConflict
	}
	c.mu.Unlock()
	if m == nil {
		return nil, errNotPending
	}
	m.mu.Lock()
	request := m.pending[str(a["eventId"])]
	m.mu.Unlock()
	if request.Type != "approval" || request.ToolName != tool || request.SessionID != a["agentId"] ||
		a["callId"] != nil && a["callId"] != request.CallID || request.cancelReply != nil {
		return nil, errNotPending
	}
	if op == "taskApproval" {
		return object{"event": request.Event}, nil
	}
	if request.EventID != p["occurrence"] {
		return nil, errNotPending
	}
	if err := c.Respond(ctx, request.EventID, decision, nil); err != nil {
		if errors.Is(err, errNotPending) {
			return nil, errNotPending
		}
		return nil, errTaskUnknown
	}
	return object{"submitted": true}, nil
}
