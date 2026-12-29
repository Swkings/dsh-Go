package dsh

import (
	"context"
	"slices"
)

// ArchiveSessions is issued after the drawer's undo window, so the original
// $events connection must still own every operation, including the list read.
func (c *Client) ArchiveSessions(ctx context.Context, scope string, ids []string) ([]string, error) {
	m := c.signalMux()
	if m == nil || scope == "" || m.listScope != scope {
		return nil, errDisconnected
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-m.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	current := func() bool {
		return ctx.Err() == nil && c.life.Err() == nil && c.signalMux() == m
	}
	confirmed := make([]string, 0, len(ids))
	var archived []string
	for _, id := range ids {
		if !current() {
			return nil, errDisconnected
		}
		rows, err := c.Sessions(ctx)
		if err != nil || !slices.ContainsFunc(rows, func(s Session) bool {
			return s.SessionID == id && !s.Blank && s.Origin != "subagent"
		}) {
			continue
		}
		if !slices.Contains(archived, id) {
			if !current() {
				return nil, errDisconnected
			}
			value, err := c.Call(ctx, "workspace/archiveSession", object{
				"request": object{"sessionId": id, "stopActivity": true},
			})
			if err != nil {
				continue
			}
			archived = archiveIDs(obj(value)["archivedSessionIds"])
		}
		if slices.Contains(archived, id) {
			confirmed = append(confirmed, id)
		}
	}
	if !current() {
		return nil, errDisconnected
	}
	return confirmed, nil
}

func archiveIDs(raw any) []string {
	var ids []string
	for _, entry := range list(raw) {
		id := str(entry)
		if id == "" {
			return nil
		}
		ids = append(ids, id)
	}
	return ids
}
