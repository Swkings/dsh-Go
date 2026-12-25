package tavern

import (
	"regexp"
	"slices"
)

var groupSeparator = regexp.MustCompile(`,\s*`)

func (s *worldScan) filterGroups(candidates, active []*worldItem) []*worldItem {
	groups := map[string][]*worldItem{}
	var keys []string
	for _, e := range candidates {
		if e.Group == "" {
			continue
		}
		for _, key := range groupSeparator.Split(e.Group, -1) {
			if key == "" {
				continue
			}
			if groups[key] == nil {
				keys = append(keys, key)
			}
			groups[key] = append(groups[key], e)
		}
	}
	orderWorldKeys(keys)
	// ST uses splice(indexOf(item),1): if another group already removed
	// the same item, -1 refers to the last candidate, not to the book.
	remove := func(e *worldItem) {
		if len(candidates) == 0 {
			return
		}
		i := slices.Index(candidates, e)
		if i < 0 {
			i = len(candidates) - 1
		}
		candidates = slices.Delete(candidates, i, i+1)
	}
	for _, key := range keys {
		group := groups[key]
		if slices.ContainsFunc(group, func(e *worldItem) bool { return e.sticky }) {
			for _, e := range group {
				if !e.sticky {
					remove(e)
				}
			}
			for _, e := range group {
				if e.cooldown {
					remove(e)
				}
			}
			delete(groups, key)
		}
	}
	scores := map[*worldItem]int{}
	for _, key := range keys {
		group := groups[key]
		if !s.Settings.GroupScoring && !slices.ContainsFunc(group, func(e *worldItem) bool { return e.groupScoring }) {
			continue
		}
		best := 0
		for _, e := range group {
			if _, ok := scores[e]; !ok {
				scores[e] = e.score(s.text(e))
			}
			best = max(best, scores[e])
		}
		groups[key] = slices.DeleteFunc(group, func(e *worldItem) bool {
			if e.groupScoring && scores[e] < best {
				remove(e)
				return true
			}
			return false
		})
	}
	for _, key := range keys {
		group := groups[key]
		if slices.ContainsFunc(active, func(e *worldItem) bool { return e.Group == key }) {
			for _, item := range group {
				remove(item)
			}
			continue
		}
		if len(group) < 2 {
			continue
		}
		var winner *worldItem
		total := 0.0
		for _, e := range group {
			total += e.GroupWeight
			if e.GroupOverride && (winner == nil || e.Order > winner.Order) {
				winner = e
			}
		}
		if winner == nil {
			roll, weight := s.random()*total, 0.0
			for _, e := range group {
				weight += e.GroupWeight
				if roll <= weight {
					winner = e
					break
				}
			}
		}
		if winner != nil {
			for _, e := range group {
				if e != winner {
					remove(e)
				}
			}
		}
	}
	return candidates
}
