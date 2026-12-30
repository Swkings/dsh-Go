package companionlight

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

type object = map[string]any

type reply struct {
	Usage
	openAI   bool
	emit     func(string)
	finished bool
	usage    object
	started  bool
	prefix   string
}

func objectOf(value any) object {
	m, _ := value.(object)
	return m
}

func count(v any) *int64 {
	n, ok := v.(json.Number)
	if !ok {
		return nil
	}
	token, err := n.Int64()
	if err != nil || token < 0 {
		return nil
	}
	return &token
}

func (r *reply) say(text string) {
	if text != "" && r.emit != nil {
		r.emit(text)
	}
}

func (r *reply) consume(data string) error {
	if r.openAI && strings.TrimSpace(data) == "[DONE]" {
		r.closeOpenAI()
		return nil
	}
	var frame object
	decoder := json.NewDecoder(strings.NewReader(data))
	decoder.UseNumber()
	if decoder.Decode(&frame) != nil || strings.TrimSpace(data[decoder.InputOffset():]) != "" {
		return nil
	}
	if frame["type"] == "error" || frame["type"] == nil && frame["error"] != nil {
		detail := objectOf(frame["error"])
		if detail["type"] == "overloaded_error" || detail["type"] == "rate_limit_error" {
			return ErrBusy
		}
		status := 0
		if code := count(detail["code"]); code != nil {
			status = int(*code)
		}
		return refusal(status, fmt.Sprint(frame["error"]))
	}
	if r.openAI {
		r.openAIChunk(frame)
		return nil
	}
	switch frame["type"] {
	case "content_block_start":
		if block := objectOf(frame["content_block"]); block["type"] == "text" {
			text, _ := block["text"].(string)
			r.say(text)
		}
	case "content_block_delta":
		if delta := objectOf(frame["delta"]); delta["type"] == "text_delta" {
			text, _ := delta["text"].(string)
			r.say(text)
		}
	case "message_delta":
		// Each message_delta.usage supersedes the entire previous count.
		if u := objectOf(frame["usage"]); u != nil {
			r.InputUncached = count(u["input_tokens"])
			r.InputCacheRead = count(u["cache_read_input_tokens"])
			r.InputCacheWrite = count(u["cache_creation_input_tokens"])
			r.OutputTokens = count(u["output_tokens"])
		}
		switch reason, _ := objectOf(frame["delta"])["stop_reason"].(string); reason {
		case "end_turn", "max_tokens", "stop_sequence", "tool_use", "pause_turn", "refusal":
			r.StopReason = reason
		}
	case "message_stop":
		r.complete()
	}
	return nil
}

func (r *reply) complete() {
	r.Complete, r.Terminal = true, "complete"
	if r.StopReason == "max_tokens" || r.StopReason == "refusal" {
		r.Terminal = r.StopReason
	}
}

func (r *reply) openAIChunk(frame object) {
	if u := objectOf(frame["usage"]); u != nil {
		r.usage = u
	}
	choices, _ := frame["choices"].([]any)
	if len(choices) == 0 {
		return
	}
	choice := objectOf(choices[0])
	delta := objectOf(choice["delta"])
	if text, _ := delta["content"].(string); text != "" {
		r.say(r.words(text))
	}
	if reason, ok := choice["finish_reason"].(string); ok {
		r.finished = true
		switch reason {
		case "length":
			r.StopReason = "max_tokens"
		case "content_filter":
			r.StopReason = "refusal"
		default:
			r.StopReason = "end_turn"
		}
	}
}

func (r *reply) closeOpenAI() {
	if !strings.HasPrefix(r.prefix, "<think>") {
		r.say(r.prefix)
	}
	if r.StopReason == "" {
		r.StopReason = "end_turn"
	}
	prompt := count(r.usage["prompt_tokens"])
	cached := count(r.usage["prompt_cache_hit_tokens"])
	if details := objectOf(r.usage["prompt_tokens_details"]); details != nil {
		cached = count(details["cached_tokens"])
	}
	if prompt != nil && cached != nil {
		*prompt -= *cached
		if *prompt < 0 {
			prompt = nil
		}
	}
	r.InputUncached = prompt
	r.InputCacheRead = cached
	r.OutputTokens = count(r.usage["completion_tokens"])
	r.complete()
}

// Some compatible services put <think> before ordinary text. Retain only
// possible tag fragments across chunks, never the hidden reasoning itself.
func (r *reply) words(text string) string {
	if r.started {
		return text
	}
	const open, close = "<think>", "</think>"
	words := strings.TrimLeftFunc(r.prefix+text, unicode.IsSpace)
	r.prefix = ""
	if strings.HasPrefix(open, words) {
		r.prefix = words
		return ""
	}
	if strings.HasPrefix(words, open) {
		_, rest, ok := strings.Cut(words, close)
		if !ok {
			r.prefix = open
			if i := strings.LastIndexByte(words, '<'); i >= len(open) && strings.HasPrefix(close, words[i:]) {
				r.prefix += words[i:]
			}
			return ""
		}
		words = strings.TrimLeftFunc(rest, unicode.IsSpace)
	}
	r.started = true
	return words
}
