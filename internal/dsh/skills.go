package dsh

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

var errSkills = errors.New("skills/unavailable")

// dsh-tool-skill only recognizes whitespace-delimited /name gestures.
var skillName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

type skillInfo struct {
	Name           string `json:"name"`
	Description    string `json:"description"`
	WhenToUse      string `json:"whenToUse,omitempty"`
	Path           string `json:"path,omitempty"`
	ModelInvocable bool   `json:"modelInvocable"`
}

func (c *Client) sessionSkills(ctx context.Context, id string) ([]skillInfo, error) {
	result, err := c.Call(ctx, "skills/list", object{"request": object{"sessionId": id}})
	items, ok := obj(result)["skills"].([]any)
	if err != nil || !ok {
		return nil, errSkills
	}
	public := func(value any) string {
		text := str(value)
		if privacy.Sensitive(text) {
			return ""
		}
		return text
	}
	rows := make([]skillInfo, 0, len(items))
	for _, raw := range items {
		entry := obj(raw)
		name := str(entry["name"])
		if !skillName.MatchString(name) || privacy.Sensitive(name) {
			continue
		}
		rows = append(rows, skillInfo{
			Name: name, Description: public(entry["description"]),
			WhenToUse: public(entry["whenToUse"]), Path: public(entry["path"]),
			ModelInvocable: entry["modelInvocable"] != false,
		})
	}
	slices.SortFunc(rows, func(a, b skillInfo) int { return strings.Compare(a.Name, b.Name) })
	return rows, nil
}

// Register before the first read to close the gap between skills/list and
// the Host's next invalidation. The shared mux never waits for this read.
func (c *Client) WatchSkills(ctx context.Context, id string, emit func(any)) error {
	if id == "" {
		return errSkills
	}
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	for {
		m, err := c.link(ctx)
		if err != nil {
			return errSkills
		}
		err = c.watchSkills(ctx, m, id, emit)
		if !errors.Is(err, errDisconnected) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (c *Client) watchSkills(ctx context.Context, m *mux, id string, emit func(any)) error {
	key := uuid()
	sub := &subscription{session: id, skills: true, ctx: ctx, queue: make(chan delivery, 1)}
	m.mu.Lock()
	m.streams[key] = sub
	m.mu.Unlock()
	defer func() { m.mu.Lock(); delete(m.streams, key); m.mu.Unlock() }()
	var previous []skillInfo
	for {
		rows, err := c.sessionSkills(ctx, id)
		if err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-m.done:
			return m.err
		case <-sub.queue:
			continue
		default:
		}
		if previous == nil || !slices.Equal(previous, rows) {
			emit(rows)
			previous = rows
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-m.done:
			return m.err
		case <-sub.queue:
		}
	}
}
