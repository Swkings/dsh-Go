package dsh

import "maps"

var usageFields = map[string]map[string]string{
	"tokenUsage": {
		"uncachedInputTokens": "uncachedInput", "outputTokens": "output",
		"cacheReadTokens": "cacheRead", "cacheWriteTokens": "cacheWrite",
	},
	"contextPressure": {
		"pressureTokens": "pressureTokens", "projectedTokens": "projectedTokens", "contextWindow": "contextWindow",
	},
	"contextBreakdown": {
		"systemTokens": "systemTokens", "toolsTokens": "toolsTokens", "messageTokens": "messageTokens",
	},
	"sessionStats": {"turns": "turns", "llmMs": "llmMs", "toolMs": "toolMs"},
}

type usagePanel struct {
	seq    map[string]int64
	values map[string]int64
}

// An update replaces one complete section. A late cold read can still fill
// other sections, including those committed at the very same sequence.
func (u *usagePanel) replace(key string, seq int64, raw any) bool {
	if seen, ok := u.seq[key]; ok && seq <= seen {
		return false
	}
	if u.seq == nil {
		u.seq = make(map[string]int64)
		u.values = make(map[string]int64)
	}
	u.seq[key] = seq
	changed := false
	for src, dst := range usageFields[key] {
		value, ok := obj(raw)[src].(float64)
		old, had := u.values[dst]
		if ok == had && (!ok || old == int64(value)) {
			continue
		}
		changed = true
		if ok {
			u.values[dst] = int64(value)
		} else {
			delete(u.values, dst)
		}
	}
	return changed
}

func (u *usagePanel) merge(projection object) bool {
	if projection == nil {
		return false
	}
	n, ok := integer(projection["asOfSeq"])
	if !ok {
		n = -1
	}
	values := obj(projection["values"])
	changed := false
	for key := range usageFields {
		if u.replace(key, n, values[key]) {
			changed = true
		}
	}
	return changed
}

func (u *usagePanel) delta(frame object, seq int64) bool {
	changed := false
	for key := range usageFields {
		if v, ok := panelDelta(frame, key); ok && u.replace(key, seq, v) {
			changed = true
		}
	}
	return changed
}

func (u *usagePanel) view() map[string]int64 {
	if len(u.values) == 0 {
		return nil
	}
	return maps.Clone(u.values)
}
