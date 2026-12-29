package dsh

import (
	"context"
	"encoding/json"
)

type chatStarter struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Text     string `json:"text"`
}

type chatStarters [6]chatStarter

func (items chatStarters) MarshalJSON() ([]byte, error) {
	n := 0
	for n < len(items) && items[n].Title != "" {
		n++
	}
	return json.Marshal(items[:n])
}

// The welcome screen has no chat scope. Take its read scope only from
// this Client's latest successful session/list, never from the WebView.
type starterScope struct {
	id      string
	changed chan struct{}
}

func (s *starterScope) update(sessions []Session) {
	best, rank := Session{}, 4
	for _, candidate := range sessions {
		r := 0
		if candidate.Origin == "subagent" {
			r += 2
		}
		if candidate.Blank {
			r++
		}
		if r < rank || r == rank && candidate.UpdatedAt > best.UpdatedAt {
			best, rank = candidate, r
		}
	}
	if s.id != best.SessionID {
		s.id = best.SessionID
		if s.changed != nil {
			close(s.changed)
			s.changed = nil
		}
	}
}

func (c *Client) WatchChatStarters(ctx context.Context, emit func(any)) error {
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	for {
		c.mu.Lock()
		if c.starters.changed == nil {
			c.starters.changed = make(chan struct{})
		}
		id, changed := c.starters.id, c.starters.changed
		c.mu.Unlock()

		if id != "" {
			if _, err := c.link(ctx); err != nil {
				return errDisconnected
			}
			err := c.watchChatUI(ctx, id, changed, emit)
			select {
			case <-changed:
				emit(chatStarters{})
			default:
				return err
			}
		} else {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-changed:
			}
		}
	}
}
