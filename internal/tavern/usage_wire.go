package tavern

import (
	"bytes"
	"encoding/json"
	"math"
)

// A provider may report cumulative usage on several chunks, including a
// trailing chunk with choices: []. Only the latest usage object is authoritative.
type wireUsage struct {
	complete    bool
	requested   string
	finish      string
	startedAtMs int64
	last        *ReportedUsage
}

func (u *wireUsage) observe(frame response) {
	if u == nil {
		return
	}
	if part := primaryChoice(frame.Choices); part != nil && part.Finish != "" {
		u.finish = part.Finish
	}
	if len(frame.Usage) == 0 {
		return
	}
	var values map[string]any
	decoder := json.NewDecoder(bytes.NewReader(frame.Usage))
	decoder.UseNumber()
	if decoder.Decode(&values) != nil || values == nil {
		u.complete = false
		return
	}
	cache := values["prompt_cache_hit_tokens"]
	if cache == nil {
		details, _ := values["prompt_tokens_details"].(map[string]any)
		cache = details["cached_tokens"]
	}
	u.complete = true
	for _, value := range []any{values["prompt_tokens"], cache, values["completion_tokens"]} {
		if _, ok := storyInt(value); !ok {
			u.complete = false
		}
	}
	model := u.requested
	json.Unmarshal(frame.Model, &model)
	u.last = &ReportedUsage{
		Model: model, StartedAtMs: u.startedAtMs,
		PromptTokens:     reportedTokens(values["prompt_tokens"]),
		CacheHitTokens:   reportedTokens(cache),
		CompletionTokens: reportedTokens(values["completion_tokens"]),
	}
}

// Match the ordinary Dart model client's num.toInt(), without rounding
// integral counters through float64 or treating numeric strings as counts.
func reportedTokens(value any) int64 {
	n, ok := value.(json.Number)
	if !ok {
		return 0
	}
	if i, err := n.Int64(); err == nil {
		return i
	}
	f, err := n.Float64()
	if err != nil {
		return 0
	}
	if f >= math.MaxInt64 {
		return math.MaxInt64
	}
	if f <= math.MinInt64 {
		return math.MinInt64
	}
	return int64(f)
}

// A partial or overflowing sum would understate the cost of a multi-request
// turn. Single-request reports keep the legacy normalization above.
func (u *wireUsage) include(request int, part wireUsage) {
	if request == 1 {
		*u = part
		return
	}
	u.finish = part.finish
	if !u.complete || !part.complete {
		u.complete = false
		u.last = nil
		return
	}
	a, b := u.last, part.last
	if a.PromptTokens > math.MaxInt64-b.PromptTokens || a.CacheHitTokens > math.MaxInt64-b.CacheHitTokens || a.CompletionTokens > math.MaxInt64-b.CompletionTokens {
		u.complete = false
		u.last = nil
		return
	}
	a.Model = u.requested
	a.PromptTokens += b.PromptTokens
	a.CacheHitTokens += b.CacheHitTokens
	a.CompletionTokens += b.CompletionTokens
}
