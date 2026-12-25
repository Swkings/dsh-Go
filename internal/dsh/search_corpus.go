package dsh

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
)

// Kept in memory on the authenticated Client. Never cache the raw projections,
// search terms, other sessions' hidden prompts, attachments or tool output.
type searchCache struct {
	disabled bool
	rows     []searchRow
}

type searchRow struct {
	id             string
	updated        int64
	users, replies []string
	loaded         bool
}

func (r searchRow) empty() bool { return len(r.users) == 0 && len(r.replies) == 0 }

func searchSnapshot(s Session, values object) searchRow {
	r := searchRow{id: s.SessionID, updated: s.UpdatedAt}
	r.extract(values)
	r.loaded = !r.empty()
	return r
}

func (r *searchRow) extract(values object) {
	seen := map[string]bool{}
	add := func(dst *[]string, v string) {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			*dst = append(*dst, v)
			seen[v] = true
		}
	}
	for _, slot := range inboxSlots {
		for _, item := range slices.Backward(list(obj(values["inbox"])[slot])) {
			msg := obj(item)
			kind := str(obj(msg["source"])["kind"])
			if kind != "user" && kind != "user-rpc" {
				continue
			}
			parts := []string{}
			for _, block := range list(msg["content"]) {
				p := obj(block)
				if t := strings.TrimSpace(str(p["text"])); p["type"] == "text" && t != "" {
					parts = append(parts, t)
				}
			}
			add(&r.users, strings.Join(parts, "\n"))
		}
	}
	turns := list(values["turnOutline"])
	for _, turn := range slices.Backward(turns) {
		add(&r.users, str(obj(turn)["prompt"]))
	}
	clear(seen)
	for _, turn := range slices.Backward(turns) {
		add(&r.replies, str(obj(turn)["response"]))
	}
}

// A fresh list prunes deleted conversations. Hosts may omit turn outlines on
// the list, in which case reuse a cold read only for the same update time.
func (s *searchCache) replace(rows []searchRow) {
	known := map[string]searchRow{}
	for _, row := range s.rows {
		if row.loaded && row.updated != 0 {
			known[row.id] = row
		}
	}
	for i, row := range rows {
		if old, ok := known[row.id]; ok && !row.loaded && old.updated == row.updated {
			rows[i] = old
		}
	}
	s.rows = rows
}

func (c *Client) searchCorpus(ctx context.Context) ([]searchRow, bool, error) {
	c.mu.Lock()
	rows := slices.Clone(c.search.rows)
	c.mu.Unlock()
	if rows == nil {
		if _, err := c.Sessions(ctx); err != nil {
			return nil, false, err
		}
		c.mu.Lock()
		rows = slices.Clone(c.search.rows)
		c.mu.Unlock()
	}
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	var missing []int
	for i, row := range rows {
		if !row.loaded {
			missing = append(missing, i)
		}
	}
	if len(missing) == 0 {
		return rows, false, nil
	}
	slices.SortStableFunc(missing, func(i, j int) int { return cmp.Compare(rows[j].updated, rows[i].updated) })
	// Same cap and worker count as HostContentSearch. session/projections
	// observes cold sessions without opening an agent or replaying the log.
	todo := missing[:min(len(missing), 30)]
	var wg sync.WaitGroup
	workers := min(len(todo), 4)
	for start := range workers {
		wg.Go(func() {
			for index := start; index < len(todo) && ctx.Err() == nil; index += workers {
				row := &rows[todo[index]]
				v, err := c.Call(ctx, "session/projections", object{"request": object{"sessionId": row.id}})
				if EndpointAbsent(err, "session/projections") {
					return
				}
				values := obj(obj(v)["values"])
				if err != nil || values == nil {
					continue
				}
				row.extract(values)
				row.loaded = true
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	latest := map[string]searchRow{}
	for _, i := range todo {
		if row := rows[i]; row.loaded {
			latest[row.id] = row
		}
	}
	c.mu.Lock()
	for i, row := range c.search.rows {
		if cached, ok := latest[row.id]; ok && !row.loaded && row.updated == cached.updated {
			c.search.rows[i] = cached
		}
	}
	c.mu.Unlock()
	loaded := 0
	for _, row := range rows {
		if row.loaded {
			loaded++
		}
	}
	if loaded == 0 {
		return nil, true, ErrSearchUnavailable
	}
	return rows, loaded < len(rows), nil
}
