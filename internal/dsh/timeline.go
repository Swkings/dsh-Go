package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"
)

const TimelineCheckpointBytes = 2 << 20

var ErrTimelineEdit = errors.New("dsh/invalid-timeline-edit")

func (t TimelineTarget) valid() bool {
	switch t.Kind {
	case "tree":
		return t.Tree != "" && t.Task == "" && t.Report == ""
	case "task":
		return t.Tree != "" && t.Task != "" && t.Report == ""
	case "report":
		return t.Report != "" && t.Tree == "" && t.Task == ""
	}
	return false
}

func (e TimelineEdit) payload(sessionID string) (object, error) {
	p := object{"sessionId": sessionID, "action": e.Action}
	switch e.Action {
	case "import":
		if e.ID == "" || e.Content == "" || len(e.Content) > TimelineCheckpointBytes || !utf8.ValidString(e.Content) {
			return nil, ErrTimelineEdit
		}
		p["id"], p["content"], p["copy"], p["continue"] = e.ID, e.Content, e.Copy, e.Continue
	case "remove":
		if e.Tree == "" {
			return nil, ErrTimelineEdit
		}
		p["tree"] = e.Tree
		if e.Draft != nil {
			p["draft"] = *e.Draft
		}
	case "annotate", "control":
		if !e.Target.valid() || e.ID == "" || e.Text == "" {
			return nil, ErrTimelineEdit
		}
		p["target"], p["id"], p["text"] = e.Target, e.ID, e.Text
		if e.Action == "control" {
			if e.Target.Kind == "report" || (e.Intent != "pause" && e.Intent != "resume") {
				return nil, ErrTimelineEdit
			}
			p["intent"] = e.Intent
		}
	case "delivery":
		if e.ID == "" || (e.Delivery != "accepted" && e.Delivery != "unknown") {
			return nil, ErrTimelineEdit
		}
		p["id"], p["delivery"] = e.ID, e.Delivery
	case "priority":
		if e.Tree == "" || e.Task == "" {
			return nil, ErrTimelineEdit
		}
		p["tree"], p["task"] = e.Tree, e.Task
		switch e.Priority {
		case "":
			p["priority"] = nil
		case "P0", "P1", "P2", "P3":
			p["priority"] = e.Priority
		default:
			return nil, ErrTimelineEdit
		}
	default:
		return nil, ErrTimelineEdit
	}
	return p, nil
}

// CanEditTimeline checks transport authority without issuing a write. The
// owner Host may still lack the plugin or reject an edit.
func (c *Client) CanEditTimeline() bool {
	return c != nil && c.tunnel == nil && !c.paired && c.http != nil && c.cookie != nil
}

// EditTimeline saves exactly one edit. A nil result with no error means no
// channel. A control's Dispatch flag requests a separate session prompt;
// neither this write nor its delivery receipt proves that work has paused.
func (c *Client) EditTimeline(ctx context.Context, sessionID string, edit TimelineEdit) (*TimelineResult, error) {
	if !c.CanEditTimeline() {
		return nil, nil
	}
	if sessionID == "" || c.IsSubagent(sessionID) {
		return nil, ErrTimelineEdit
	}
	// The plugin trims annotation text before it persists and echoes it.
	edit.Text = strings.TrimSpace(edit.Text)
	payload, err := edit.payload(sessionID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	id := uuid()
	// Connection RPC uses the raw edit, never Typert's /api route or args.
	res, err := c.request(ctx, http.MethodPost, "/timeline/edit", object{
		"type": "client-request", "rpcId": id, "method": "edit", "payload": payload,
	})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	// Without the optional plugin, DSH 0.3's static resource handler
	// answers the unmatched POST with 405 and this exact Allow header.
	if res.StatusCode == http.StatusNotFound ||
		res.StatusCode == http.StatusMethodNotAllowed && res.Header.Get("Allow") == "GET, HEAD" {
		return nil, nil
	}
	if res.StatusCode != http.StatusOK {
		return nil, &HTTPError{res.StatusCode}
	}
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	var envelope object
	if !utf8.Valid(raw) || json.Unmarshal(raw, &envelope) != nil || envelope["type"] != "server-response" {
		return nil, errProtocol
	}
	result := obj(envelope["result"])
	if result["ok"] == false {
		// Validation errors may echo invalid-request. Diagnostic messages
		// can include details of the submitted checkpoint, so keep only the code.
		code := str(obj(result["error"])["code"])
		if code == "" || (envelope["rpcId"] != id && envelope["rpcId"] != "invalid-request") {
			return nil, errProtocol
		}
		return nil, &RemoteError{Code: code}
	}
	if result["ok"] != true || envelope["rpcId"] != id {
		return nil, errProtocol
	}
	return edit.result(obj(result["value"]))
}
