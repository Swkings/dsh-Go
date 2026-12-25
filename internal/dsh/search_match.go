package dsh

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
)

func searchLength(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

func foldSearch(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '！' && r <= '～':
			r -= 0xfee0
		case r == '　':
			return ' '
		}
		return unicode.ToLower(r)
	}, s)
}

type searchMatch struct {
	text                 string
	terms, count, length int
}

func (m searchMatch) better(other searchMatch) bool {
	return cmp.Or(cmp.Compare(m.terms, other.terms), cmp.Compare(m.count, other.count), cmp.Compare(other.length, m.length)) > 0
}

// Repeated query terms require multiple non-overlapping occurrences. When
// terms span messages, show the one containing the most distinct matches.
func bestSearch(need map[string]int, messages []string, combined bool) searchMatch {
	var best searchMatch
	found := map[string]int{}
	for _, text := range messages {
		folded := foldSearch(text)
		m := searchMatch{text: text}
		for term, n := range need {
			count := strings.Count(folded, term)
			if !combined && count < n {
				break
			}
			if count > 0 {
				if combined {
					found[term] += count
				}
				m.count += count
				m.terms++
			}
		}
		if m.terms == 0 || !combined && m.terms != len(need) {
			continue
		}
		m.length = searchLength(text)
		if m.better(best) {
			best = m
		}
	}
	if combined {
		for term, n := range need {
			if found[term] < n {
				return searchMatch{}
			}
		}
	}
	return best
}

func (row searchRow) match(terms map[string]int, multi bool) (int, searchMatch) {
	if m := bestSearch(terms, row.users, false); m.count > 0 {
		return 0, m
	}
	if multi && len(row.users) > 1 {
		if m := bestSearch(terms, row.users, true); m.count > 0 {
			return 1, m
		}
	}
	if m := bestSearch(terms, row.replies, false); m.count > 0 {
		return 2, m
	}
	if multi && len(row.replies) > 0 {
		return 2, bestSearch(terms, slices.Concat(row.users, row.replies), true)
	}
	return 0, searchMatch{}
}

func (page *SearchPage) supplement(ctx context.Context, query string, rows []searchRow) error {
	words := strings.Fields(foldSearch(query))
	terms := map[string]int{}
	for _, word := range words {
		terms[word]++
	}
	seen := map[string]bool{}
	for _, hit := range page.Items {
		seen[hit.SessionID] = true
	}
	type ranked struct {
		id      string
		updated int64
		tier    int
		searchMatch
	}
	var hits []ranked
	for _, r := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if seen[r.id] || r.empty() {
			continue
		}
		tier, m := r.match(terms, len(words) > 1)
		if m.count > 0 {
			hits = append(hits, ranked{r.id, r.updated, tier, m})
			seen[r.id] = true
		}
	}
	slices.SortFunc(hits, func(a, b ranked) int {
		return cmp.Or(cmp.Compare(a.tier, b.tier), cmp.Compare(b.count, a.count), cmp.Compare(a.length, b.length), cmp.Compare(b.updated, a.updated), strings.Compare(a.id, b.id))
	})
	for _, hit := range hits {
		if len(page.Items) == searchPageSize {
			page.HasMore = true
			break
		}
		page.Items = append(page.Items, SearchHit{SessionID: hit.id, Snippet: searchSnippet(hit.text, terms)})
	}
	return nil
}

func searchSnippet(text string, terms map[string]int) string {
	const limit = 240
	text = strings.Join(strings.Fields(text), " ")
	if searchLength(text) <= limit {
		return text
	}
	folded := foldSearch(text)
	first := -1
	for term := range terms {
		if i := strings.Index(folded, term); i >= 0 && (first < 0 || i < first) {
			first = i
		}
	}
	units := utf16.Encode([]rune(text))
	start := 0
	if first >= 0 {
		start = max(0, searchLength(folded[:first])-limit/3)
	}
	low := func(i int) bool { return 0xdc00 <= units[i] && units[i] <= 0xdfff }
	if low(start) {
		start--
	}
	prefix, suffix := "", "…"
	size := limit - 1
	if start > 0 {
		prefix = "…"
		size--
	}
	end := min(len(units), start+size)
	if end == len(units) {
		suffix = ""
		start = end - size - 1
		if low(start) {
			start++
		}
	} else if low(end) {
		end--
	}
	return prefix + string(utf16.Decode(units[start:end])) + suffix
}
