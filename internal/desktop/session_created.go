package desktop

import (
	"context"
	"maps"
	"sync"
)

type sessionCreatedCache struct {
	batch chan struct{}
	times map[string]int64 // Zero means unavailable for this connection only.
}

// SessionCreatedAt is opt-in for rows visible under creation order. Only
// confirmed timestamps cross the bridge. Missing rows keep activity order.
func (s *Service) SessionCreatedAt(ctx context.Context, connection string, ids []string) (map[string]int64, error) {
	s.mu.Lock()
	c, cache, owner := s.client, s.created, s.draftScope.owner
	s.mu.Unlock()
	check := func() error {
		if c == nil || s.clientForConnection(connection) != c {
			return errDisconnected
		}
		return ctx.Err()
	}
	if err := check(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return map[string]int64{}, nil
	}
	// Overlapping list refreshes share the two workers and negative results.
	select {
	case cache.batch <- struct{}{}:
		defer func() { <-cache.batch }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := check(); err != nil {
		return nil, err
	}
	if cache.times == nil && owner != "" {
		s.drafts.mu.Lock()
		record, _ := s.drafts.read()
		cache.times = record.Created[owner]
		s.drafts.mu.Unlock()
	}
	if cache.times == nil {
		cache.times = make(map[string]int64)
	}
	changed := cache.fetch(ids, func(id string) int64 {
		return c.SessionCreatedAt(ctx, id)
	}, check)
	if err := check(); err != nil {
		return nil, err
	}
	times := make(map[string]int64)
	for _, id := range ids {
		if at := cache.times[id]; at > 0 {
			times[id] = at
		}
	}
	if changed && owner != "" {
		// Re-read after the network calls so a draft or folder edit made
		// during a slow page read is never overwritten.
		s.drafts.mu.Lock()
		record, err := s.drafts.read()
		if err == nil && check() == nil {
			if record.Created == nil {
				record.Created = make(map[string]map[string]int64)
			}
			if record.Created[owner] == nil {
				record.Created[owner] = make(map[string]int64)
			}
			maps.Copy(record.Created[owner], times)
			_ = s.drafts.write(record) // The in-memory cache also works without a writable vault.
		}
		s.drafts.mu.Unlock()
	}
	if err := check(); err != nil {
		return nil, err
	}
	return times, nil
}

func (cache *sessionCreatedCache) fetch(ids []string, read func(string) int64, check func() error) bool {
	queue := make(chan string, len(ids))
	queued := make(map[string]bool)
	for _, id := range ids {
		if _, known := cache.times[id]; id != "" && !known && !queued[id] {
			queue <- id
			queued[id] = true
		}
	}
	close(queue)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var changed bool
	for range min(2, len(queue)) {
		wg.Go(func() {
			for id := range queue {
				if check() != nil {
					return
				}
				at := read(id)
				mu.Lock()
				cache.times[id] = at
				changed = changed || at > 0
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return changed
}
