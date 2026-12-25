package dsh

import (
	"context"
	"errors"
	"time"
)

type AutoResumeItem struct {
	SessionID string `json:"sessionId"`
	Title     string `json:"title,omitempty"`
	Status    string `json:"status"`
	ErrorCode string `json:"errorCode,omitempty"`
}

type AutoResumeRun struct {
	RunID     string           `json:"runId"`
	StartedAt int64            `json:"startedAt"`
	Items     []AutoResumeItem `json:"items"`
}

type AutoResumeView struct {
	PreviousRun    string           `json:"previousRun"`
	SelectionLimit int              `json:"selectionLimit"`
	Items          []AutoResumeItem `json:"items"`
	EarlierRuns    []AutoResumeRun  `json:"earlierRuns"`
}

type AutoResumeDecision struct {
	Resume      []string `json:"resume"`
	Dismiss     []string `json:"dismiss"`
	Acknowledge []string `json:"acknowledge,omitempty"`
}

func autoResumeItems(raw any) ([]AutoResumeItem, error) {
	rows, ok := raw.([]any)
	if !ok {
		return nil, errProtocol
	}
	items := make([]AutoResumeItem, len(rows))
	seen := make(map[string]bool)
	for i, row := range rows {
		data := obj(row)
		id, status := str(data["sessionId"]), str(data["status"])
		if id == "" || seen[id] || status == "" {
			return nil, errProtocol
		}
		seen[id] = true
		switch status {
		case "awaiting-decision", "queued", "resuming", "resumed", "failed":
		default:
			status = "unknown"
		}
		// Host diagnostics can contain paths, credentials or plugin output.
		item := AutoResumeItem{SessionID: id, Title: str(data["title"]), Status: status}
		if data["errorCode"] == "SESSION_AUTO_RESUME_UNFLUSHED" {
			item.ErrorCode = "SESSION_AUTO_RESUME_UNFLUSHED"
		}
		items[i] = item
	}
	return items, nil
}

func autoResumeView(raw any) (*AutoResumeView, error) {
	data := obj(raw)
	previous := str(data["previousRun"])
	limit, ok := integer(data["selectionLimit"])
	runs, valid := data["earlierRuns"].([]any)
	if !ok || !valid || limit < 0 || int64(int(limit)) != limit || previous == "" {
		return nil, errProtocol
	}
	items, err := autoResumeItems(data["items"])
	if err != nil {
		return nil, err
	}
	view := &AutoResumeView{PreviousRun: previous, SelectionLimit: int(limit), Items: items, EarlierRuns: make([]AutoResumeRun, len(runs))}
	seen := make(map[string]bool)
	for i, row := range runs {
		run := obj(row)
		id := str(run["runId"])
		start, ok := integer(run["startedAt"])
		if !ok || id == "" || seen[id] {
			return nil, errProtocol
		}
		seen[id] = true
		items, err := autoResumeItems(run["items"])
		if err != nil {
			return nil, err
		}
		view.EarlierRuns[i] = AutoResumeRun{RunID: id, StartedAt: start, Items: items}
	}
	return view, nil
}

// Allows checks exactly the set offered by the current full snapshot.
// Reports from earlier runs have their own ID space and no resume action.
func (v *AutoResumeView) Allows(d AutoResumeDecision) bool {
	if len(d.Resume) > v.SelectionLimit || len(d.Resume)+len(d.Dismiss)+len(d.Acknowledge) == 0 {
		return false
	}
	status := make(map[string]string)
	for _, item := range v.Items {
		status[item.SessionID] = item.Status
	}
	for _, id := range d.Resume {
		if status[id] != "awaiting-decision" {
			return false
		}
		delete(status, id)
	}
	for _, id := range d.Dismiss {
		switch status[id] {
		case "awaiting-decision", "resumed", "failed":
			delete(status, id)
		default:
			return false
		}
	}
	reports := make(map[string]bool)
	for _, run := range v.EarlierRuns {
		reports[run.RunID] = true
	}
	for _, id := range d.Acknowledge {
		if !reports[id] {
			return false
		}
		delete(reports, id)
	}
	return true
}

// A nil view revokes the old decision scope as soon as its carrier is lost.
// Only this read subscription is reopened. An absent optional plugin ends it.
func (c *Client) WatchAutoResume(ctx context.Context, emit func(*AutoResumeView)) error {
	const endpoint = "sessionAutoResume/watch"
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	for {
		// A failed mux handshake (including HTTP 404) says nothing about this endpoint.
		if _, err := c.link(ctx); err != nil {
			return err
		}
		err := c.stream(ctx, endpoint, object{}, nil, "", func(d delivery) error {
			view, err := autoResumeView(d.item)
			if err == nil {
				emit(view)
			}
			return err
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if EndpointAbsent(err, endpoint) {
			return nil
		}
		if !errors.Is(err, errDisconnected) {
			return err
		}
		emit(nil)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// The void acknowledgement means accepted. Only watch can report restoration.
func (c *Client) DecideAutoResume(ctx context.Context, decision AutoResumeDecision) error {
	if decision.Resume == nil {
		decision.Resume = []string{}
	}
	if decision.Dismiss == nil {
		decision.Dismiss = []string{}
	}
	_, err := c.Call(ctx, "sessionAutoResume/decide", object{"decision": decision})
	return err
}
