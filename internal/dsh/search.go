package dsh

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
)

const searchPageSize = 20

type SearchHit struct {
	SessionID string `json:"sessionId"`
	Snippet   string `json:"snippet"`
}
type SearchPage struct {
	Items   []SearchHit `json:"items"`
	HasMore bool        `json:"hasMore"`
	Partial bool        `json:"partial"`
}

var ErrSearchUnavailable = errors.New("dsh/search-unavailable")

func indexUnavailable(err error) bool {
	if EndpointAbsent(err, "session/search") {
		return true
	}
	remote, ok := errors.AsType[*RemoteError](err)
	if !ok {
		return false
	}
	switch remote.Code {
	case "gateway/method-unavailable", "gateway/service-unavailable", "gateway/lookup-unavailable":
		return true
	}
	message := strings.ToLower(remote.Message)
	return strings.Contains(message, "search is disabled") || strings.Contains(message, "search is unavailable") || strings.Contains(message, "search_disabled")
}

func (c *Client) indexedSearch(ctx context.Context, query string) (SearchPage, error) {
	page := SearchPage{Items: []SearchHit{}}
	value, err := c.Call(ctx, "session/search", object{"request": object{"query": query}})
	if err != nil {
		return page, err
	}
	raw := obj(value)
	items, ok := raw["items"].([]any)
	if !ok {
		return page, errProtocol
	}
	page.HasMore = raw["hasMore"] == true
	for _, item := range items {
		row := obj(item)
		id, snippet := str(row["sessionId"]), str(row["snippet"])
		if id == "" {
			return page, errProtocol
		}
		if len(page.Items) == searchPageSize {
			page.HasMore = true
			break
		}
		page.Items = append(page.Items, SearchHit{SessionID: id, Snippet: snippet})
	}
	return page, nil
}

// session/search is authoritative. The lightweight fallback only supplements
// an incomplete Han page (unicode61 tokenizes long runs as a single token),
// or a host that explicitly lacks the search service or its optional index.
func (c *Client) SearchSessions(ctx context.Context, query string) (SearchPage, error) {
	page := SearchPage{Items: []SearchHit{}}
	query = strings.TrimSpace(query)
	if query == "" || searchLength(query) > 500 {
		return page, nil
	}
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	deadline, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	c.mu.Lock()
	disabled := c.search.disabled
	c.mu.Unlock()
	if !disabled {
		var err error
		page, err = c.indexedSearch(deadline, query)
		if deadline.Err() != nil {
			return page, deadline.Err()
		}
		if err != nil {
			if !indexUnavailable(err) {
				return page, err
			}
			c.mu.Lock()
			c.search.disabled = true
			c.mu.Unlock()
			disabled = true
		} else if page.HasMore || len(page.Items) == searchPageSize || strings.IndexFunc(query, func(r rune) bool { return unicode.Is(unicode.Han, r) }) < 0 {
			return page, nil
		}
	}
	rows, partial, err := c.searchCorpus(deadline)
	if ctx.Err() != nil {
		return SearchPage{Items: []SearchHit{}}, ctx.Err()
	}
	if err != nil {
		if disabled {
			return page, err
		}
		page.Partial = true
		return page, nil
	}
	page.Partial = partial || disabled
	if err = page.supplement(deadline, query, rows); err != nil {
		if disabled || ctx.Err() != nil {
			return SearchPage{Items: []SearchHit{}}, err
		}
		page.Partial = true
	}
	return page, nil
}
