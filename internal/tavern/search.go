package tavern

import (
	"strings"
	"unicode"
)

type SearchHit struct {
	Node    int    `json:"node"`
	Speaker string `json:"speaker"`
	Text    string `json:"text"`
}

// Match SQLite's built-in lower(), which folds ASCII letters only.
func searchFold(text string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, text)
}

// Search includes unselected continuations and swipes. Go trees use append
// order, and only visible nodes can be opened by Change(..., "select", ...).
func (l *Library) Search(cardID, id, query string) ([]SearchHit, error) {
	path, err := l.path(cardID, id)
	if err != nil {
		return nil, err
	}
	t, err := readTree(path)
	if err != nil {
		return nil, err
	}
	hits := []SearchHit{}
	if strings.TrimFunc(query, func(r rune) bool { return unicode.IsSpace(r) || r == '\ufeff' }) == "" {
		return hits, nil
	}
	needle := searchFold(query)
	for i := len(t) - 1; i > 0 && len(hits) < 50; i-- {
		n := t[i]
		if !n.visible() {
			continue
		}
		speaker, text := n.text("name"), n.text("mes")
		if strings.Contains(searchFold(text), needle) || strings.Contains(searchFold(speaker), needle) {
			hits = append(hits, SearchHit{Node: i, Speaker: speaker, Text: text})
		}
	}
	return hits, nil
}
