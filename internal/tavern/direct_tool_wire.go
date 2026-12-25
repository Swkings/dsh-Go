package tavern

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"strings"
	"unicode/utf8"
)

func (c Channel) directRequest(target string, input any) ([]byte, error) {
	content, err := directJSON(input)
	if err != nil {
		return nil, errors.New("tavern/invalid-director-input")
	}
	if len(content) > 1024*1024 {
		return nil, errors.New("tavern/director-input-limit")
	}
	strict := deepSeekEndpoint(target)
	body := map[string]any{
		"model":    c.Model,
		"messages": []Message{{Role: "system", Content: directorSystemPrompt}, {Role: "user", Content: content}},
		"stream":   false, "max_tokens": 4096,
		"tools":       []any{directToolDefinition(strict)},
		"tool_choice": map[string]any{"type": "function", "function": map[string]string{"name": "direct"}},
	}
	if strict {
		body["thinking"] = map[string]string{"type": "disabled"}
	}
	return json.Marshal(body)
}

func (c Channel) direct(ctx context.Context, input any, persona string) (*DirectOutput, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	target, err := endpoint(c.Endpoint)
	if err != nil {
		return nil, err
	}
	body, err := c.directRequest(target, input)
	if err != nil {
		return nil, err
	}
	res, err := c.completionRequest(ctx, target, body, "application/json")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	output, err := readDirectOutput(res.Body, media == "text/event-stream", persona)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return output, err
}

// Only arguments concatenate. Repeated metadata must describe one call,
// identified by ordinal for a message or by explicit index for SSE fragments.
type directCall struct {
	index          int64
	id, kind, name string
	arguments      strings.Builder
	finished       bool
}

func readDirectOutput(r io.Reader, stream bool, persona string) (*DirectOutput, error) {
	call := directCall{index: -1}
	if stream {
		_, err := readModelEvents(r, func(event []byte) error { return call.frame(event, true) })
		if err != nil {
			return nil, err
		}
	} else {
		raw, err := io.ReadAll(r)
		if err != nil {
			return nil, errors.New("tavern/stream-interrupted")
		}
		if err := call.frame(raw, false); err != nil {
			return nil, err
		}
	}
	if !call.finished || call.id == "" || call.kind != "function" || call.name != "direct" {
		return nil, errInvalidDirectOutput
	}
	return parseDirectOutput([]byte(call.arguments.String()), persona)
}

func (c *directCall) frame(raw []byte, stream bool) error {
	var frame map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if !utf8.Valid(raw) || dec.Decode(&frame) != nil || dec.Decode(new(any)) != io.EOF || frame == nil || frame["error"] != nil {
		return errInvalidDirectOutput
	}
	choices, ok := frame["choices"].([]any)
	if !ok || len(choices) == 0 {
		if stream && frame["usage"] != nil {
			return nil
		}
		return errInvalidDirectOutput
	}
	choice, _ := choices[0].(map[string]any)
	key := "message"
	if stream {
		key = "delta"
	}
	msg, _ := choice[key].(map[string]any)
	calls, ok := msg["tool_calls"].([]any)
	if (!ok && msg["tool_calls"] != nil) || c.finished {
		return errInvalidDirectOutput
	}
	for i, entry := range calls {
		row, _ := entry.(map[string]any)
		index := int64(i)
		if stream {
			n, _ := row["index"].(json.Number)
			var err error
			index, err = n.Int64()
			if err != nil || index < 0 {
				return errInvalidDirectOutput
			}
		}
		if row == nil || (c.index >= 0 && c.index != index) {
			return errInvalidDirectOutput
		}
		c.index = index
		if !c.fragment(row) {
			return errInvalidDirectOutput
		}
	}
	if reason := choice["finish_reason"]; reason != nil {
		if reason != "stop" && reason != "tool_calls" {
			return errInvalidDirectOutput
		}
		c.finished = true
	}
	return nil
}

func (c *directCall) fragment(row map[string]any) bool {
	field := func(obj map[string]any, key string, dst *string) bool {
		value, present := obj[key]
		if !present {
			return true
		}
		text, ok := value.(string)
		if !ok || text == "" || (*dst != "" && *dst != text) {
			return false
		}
		*dst = text
		return true
	}
	if !field(row, "id", &c.id) || !field(row, "type", &c.kind) {
		return false
	}
	fn, present := row["function"]
	if !present {
		return true
	}
	fields, ok := fn.(map[string]any)
	if !ok || !field(fields, "name", &c.name) {
		return false
	}
	if value, ok := fields["arguments"]; ok {
		part, ok := value.(string)
		if !ok || len(part) > 1024*1024-c.arguments.Len() {
			return false
		}
		c.arguments.WriteString(part)
	}
	return true
}
