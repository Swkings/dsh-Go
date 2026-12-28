package tavern

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"unicode"
)

type worldState struct {
	Timed       json.RawMessage `json:"timedWorldInfo,omitempty"`
	Decorators  json.RawMessage `json:"decoratorState,omitempty"`
	Greeting    *int            `json:"greetingIndex,omitempty"`
	packRuntime json.RawMessage
	packIssues  []string
}

type worldTimers struct {
	state       worldState
	count       int
	timed       map[string]any
	effects     map[string]map[string]any
	history     map[string]any
	pack        storyObject
	packChanged bool
}

func trimWorldSpace(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r == '\ufeff' || r != '\u0085' && unicode.IsSpace(r) })
}

func worldNumber(x any) float64 {
	switch n := x.(type) {
	case float64:
		return n
	case nil:
		return 0
	case bool:
		if n {
			return 1
		}
		return 0
	}
	s := trimWorldSpace(worldString(x))
	if s == "" {
		return 0
	}
	if len(s) > 2 && s[0] == '0' && strings.ContainsRune("xXoObB", rune(s[1])) {
		if n, err := strconv.ParseUint(s, 0, 64); err == nil {
			return float64(n)
		}
	} else if !strings.ContainsAny(s, "xX_") {
		if n, err := strconv.ParseFloat(s, 64); err == nil {
			return n
		}
	}
	return math.NaN()
}

func worldTruthy(x any) bool {
	return x != nil && x != false && x != "" && x != float64(0)
}

func worldMap(raw json.RawMessage) map[string]any {
	var m map[string]any
	json.Unmarshal(raw, &m)
	if m == nil {
		return map[string]any{}
	}
	return m
}

func (in *worldInput) timers(items []*worldItem) *worldTimers {
	t := &worldTimers{count: len(in.Messages), state: in.Metadata, timed: worldMap(in.Metadata.Timed),
		effects: map[string]map[string]any{}, history: worldMap(in.Metadata.Decorators)}
	t.state.packRuntime, t.state.packIssues = nil, nil
	if len(in.packSources) > 0 {
		t.loadPackWorld(in.packRuntime, items, in.DryRun)
	}
	index := map[string]*worldItem{}
	for _, e := range items {
		e.delayed = worldTruthy(e.Delay) && float64(t.count) < worldNumber(e.Delay)
		if e.pack != nil {
			continue
		}
		index[strconv.FormatInt(e.hash, 10)] = e
	}
	for _, kind := range []string{"sticky", "cooldown"} {
		rows := map[string]any{}
		switch v := t.timed[kind].(type) {
		case map[string]any:
			rows = v
		case []any:
			for i, row := range v {
				rows[strconv.Itoa(i)] = row
			}
		}
		for key, row := range rows {
			switch row.(type) {
			case map[string]any, []any:
			default:
				delete(rows, key)
			}
		}
		t.effects[kind] = rows
	}
	if !in.DryRun {
		t.check("sticky", index)
		t.check("cooldown", index)
	}
	return t
}

func (t *worldTimers) put(kind string, e *worldItem, duration any, protected bool) {
	var end any = float64(t.count) + worldNumber(duration)
	if v := end.(float64); math.IsNaN(v) || math.IsInf(v, 0) {
		end = nil
	}
	t.effects[kind][e.timerKey] = map[string]any{"hash": e.hash, "start": t.count, "end": end, "protected": protected}
}

func (t *worldTimers) check(kind string, index map[string]*worldItem) {
	values := t.effects[kind]
	for key, value := range values {
		record, _ := value.(map[string]any)
		// Expiry of sticky creates a fresh protected cooldown for this pass.
		if _, fresh := record["hash"].(int64); fresh {
			continue
		}
		e := index[worldString(record["hash"])]
		if e != nil && e.legacyMemoryKey != "" && key == e.legacyMemoryKey {
			// Retain the saved interval. A second timer would extend it past
			// expiry and might overwrite the cooldown just started by sticky.
			delete(values, key)
			if values[e.timerKey] != nil {
				continue
			}
			key = e.timerKey
			values[key] = value
		}
		if start, ok := record["start"]; ok && float64(t.count) <= worldNumber(start) && !worldTruthy(record["protected"]) {
			delete(values, key)
			continue
		}
		if e != nil && ((kind == "sticky" && !worldTruthy(e.Sticky)) || (kind == "cooldown" && !worldTruthy(e.Cooldown))) {
			delete(values, key)
			continue
		}
		if end, ok := record["end"]; ok && float64(t.count) >= worldNumber(end) {
			delete(values, key)
			if e != nil && kind == "sticky" && worldTruthy(e.Cooldown) {
				t.put("cooldown", e, e.Cooldown, true)
				e.cooldown = true
			}
		} else if e != nil {
			if kind == "sticky" {
				e.sticky = true
			} else {
				e.cooldown = true
			}
		}
	}
}

func (t *worldTimers) previous(e *worldItem) (map[string]any, int64) {
	if e.pack != nil {
		matches, _ := storyInt(e.pack.row["matches"])
		return e.pack.row, matches
	}
	rec, _ := t.history[strconv.FormatInt(e.hash, 10)].(map[string]any)
	matches, _ := rec["matches"].(float64)
	return rec, max(0, int64(matches))
}

func (t *worldTimers) finish(hits []*worldItem, dryRun bool) worldState {
	if !dryRun {
		for _, e := range hits {
			if e.pack != nil {
				t.admitPackWorld(e)
				continue
			}
			if worldTruthy(e.Sticky) && t.effects["sticky"][e.timerKey] == nil {
				t.put("sticky", e, e.Sticky, false)
			}
			if worldTruthy(e.Cooldown) && t.effects["cooldown"][e.timerKey] == nil {
				t.put("cooldown", e, e.Cooldown, false)
			}
			rec, count := t.previous(e)
			if rec["lastMessageCount"] == float64(t.count) {
				continue
			}
			if rec == nil {
				rec = map[string]any{}
			}
			rec["matches"], rec["lastMessageCount"] = float64(count+1), float64(t.count)
			t.history[strconv.FormatInt(e.hash, 10)] = rec
		}
	}
	for kind, rows := range t.effects {
		// JS arrays lose named keys when serialized; deleted indices become null.
		if list, ok := t.timed[kind].([]any); ok {
			for i := range list {
				list[i] = rows[strconv.Itoa(i)]
			}
		} else {
			t.timed[kind] = rows
		}
	}
	t.state.Timed = encoded(t.timed)
	t.state.Decorators = encoded(t.history)
	if t.packChanged {
		t.state.packRuntime = encoded(t.pack)
	}
	return t.state
}
