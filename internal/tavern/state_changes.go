package tavern

import (
	"fmt"
	"math"
	"strconv"
)

type stateWriter struct {
	path       []string
	actor, why string
}

// A rejected operation may itself be non-JSON. Its receipt still needs to
// round-trip without silently changing an invalid numeric value to null.
func stateAudit(value any) any {
	switch v := value.(type) {
	case storyObject:
		out := storyObject{}
		for k, x := range v {
			out[k] = stateAudit(x)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = stateAudit(x)
		}
		return out
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return storyObject{"nonJsonNumber": (&storyLogic{}).text(v)}
		}
	}
	if !storyFinite(value) {
		return storyObject{"nonJsonType": fmt.Sprintf("%T", value)}
	}
	return value
}

// A move can change the identity of every index without changing the array
// length. A structural write therefore reports the whole container once.
func stateDifference(before, after any, beforeExists, afterExists bool, containers map[string]bool) []any {
	rows := []any{}
	var walk func(any, any, bool, bool, string)
	walk = func(a, b any, had, has bool, path string) {
		if had == has && stateEqual(a, b) {
			return
		}
		if had && has && !containers[path] {
			switch old := a.(type) {
			case storyObject:
				if next, ok := b.(storyObject); ok {
					for _, key := range storyKeys(old) {
						value, present := next[key]
						walk(old[key], value, true, present, stateChild(path, key))
					}
					for _, key := range storyKeys(next) {
						if _, present := old[key]; !present {
							walk(nil, next[key], false, true, stateChild(path, key))
						}
					}
					return
				}
			case []any:
				if next, ok := b.([]any); ok && len(old) == len(next) {
					for i, v := range old {
						walk(v, next[i], true, true, stateChild(path, strconv.Itoa(i)))
					}
					return
				}
			}
		}
		if !had {
			a = nil
		}
		if !has {
			b = nil
		}
		rows = append(rows, storyObject{"path": path, "oldExists": had, "old": storyCopy(a), "newExists": has, "new": storyCopy(b)})
	}
	walk(before, after, beforeExists, afterExists, "")
	return rows
}

func (s *stateSession) recordDerived(c stateCandidate) {
	for _, path := range c.Derived {
		s.writes = append(s.writes, stateWriter{path, "rules", "derive"})
	}
}

func (s *stateSession) changes() []any {
	rows := stateDifference(s.baseline, s.Value, s.baselineExists, s.ValueExists, s.structural)
	for _, raw := range rows {
		row := raw.(storyObject)
		tokens, _ := stateTokens(row["path"])
		row["actor"], row["why"] = "rules", "initialization"
		for i := len(s.writes) - 1; i >= 0; i-- {
			w := s.writes[i]
			if statePrefix(tokens, w.path) || statePrefix(w.path, tokens) {
				row["actor"], row["why"] = w.actor, w.why
				break
			}
		}
	}
	return rows
}
