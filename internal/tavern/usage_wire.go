package tavern

import (
	"bytes"
	"encoding/json"
	"math"
)

// A provider may report cumulative usage on several chunks, including a
// trailing chunk with choices: []. Only the latest usage object is authoritative.
type wireUsage struct {
	requested   string
	finish      string
	startedAtMs int64
	last        *ReportedUsage
}

func (u *wireUsage) observe(frame response) {
	if u == nil {
		return
	}
	if len(frame.Choices) != 0 && frame.Choices[0].Finish != "" {
		u.finish = frame.Choices[0].Finish
	}
	if len(frame.Usage) == 0 {
		return
	}
	var values map[string]any
	decoder := json.NewDecoder(bytes.NewReader(frame.Usage))
	decoder.UseNumber()
	if decoder.Decode(&values) != nil || values == nil {
		return
	}
	cache := values["prompt_cache_hit_tokens"]
	if cache == nil {
		details, _ := values["prompt_tokens_details"].(map[string]any)
		cache = details["cached_tokens"]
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
