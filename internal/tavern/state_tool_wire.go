package tavern

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"unicode/utf8"
)

type stateBatch struct {
	source string
	ops    []any
	issues []any
}

// The original ModelToolAccumulator budgets the whole response, including
// malformed fragments. A bad call alone does not invalidate its siblings.
const stateToolArgumentLimit = 1 << 20

type stateToolCalls struct {
	snapshot                    *rollSnapshot
	remember, memoryOnly        bool
	calls                       map[int64]*stateToolCall
	finish, blocked, unassigned string
	escaped, unassignedBytes    int
}

type stateToolCall struct {
	id, kind, name, problem string
	arguments               []byte
}

func (s *stateToolCalls) observe(raw []byte, stream bool) {
	if s == nil || s.blocked != "" && (s.snapshot == nil || s.snapshot.seen) {
		return
	}
	var frame struct {
		Error   any
		Choices []modelChoice[fields]
	}
	if !utf8.Valid(raw) || json.Unmarshal(raw, &frame) != nil || frame.Error != nil {
		s.blocked = "invalid_tool_response"
		return
	}
	choice := primaryChoice(frame.Choices)
	if choice == nil {
		return
	}
	if s.finish != "" {
		s.blocked = "terminal-not-normal"
	} else {
		s.finish = choice.Finish
	}
	message := choice.Message
	if stream {
		message = choice.Delta
	}
	if s.snapshot != nil && s.blocked == "" {
		s.snapshot.observe(message)
	}
	data := message["tool_calls"]
	if data == nil {
		return
	}
	var calls []json.RawMessage
	if json.Unmarshal(data, &calls) != nil {
		s.unassigned = "invalid_tool_calls"
		return
	}
	for pos, item := range calls {
		if s.blocked == "" {
			s.add(item, int64(pos), stream)
			continue
		}
		// An overflow invalidates the entire follow-up even if the first
		// requested draw appears after the limit. Retain only that signal.
		if s.snapshot == nil || s.snapshot.seen {
			return
		}
		var call struct{ Function struct{ Name string } }
		if json.Unmarshal(item, &call) == nil && call.Function.Name == "roll" {
			s.snapshot.seen = true
		}
	}
}

func (s *stateToolCalls) add(raw json.RawMessage, index int64, stream bool) {
	var row, fn fields
	if json.Unmarshal(raw, &row) != nil || row == nil {
		if stream {
			s.unassigned = "invalid_tool_call"
			return
		}
		row = nil
	}
	funcOK := readObject(row["function"], &fn)
	if s.snapshot != nil && storyJSON(fn["name"]) == "roll" {
		s.snapshot.seen = true
	}
	part := fn["arguments"]
	if stream {
		var ok bool
		index, ok = storyInt(storyJSON(row["index"]))
		if !ok {
			s.unassigned = "invalid_index"
			var text string
			json.Unmarshal(part, &text)
			s.unassignedBytes += len(text)
			if s.unassignedBytes > stateToolArgumentLimit {
				s.blocked = "tool_arguments_limit"
			}
			return
		}
	}
	if s.calls == nil {
		s.calls = map[int64]*stateToolCall{}
	}
	call := s.calls[index]
	if call == nil {
		if len(s.calls) == 64 {
			s.blocked = "tool_call_limit"
			return
		}
		call = &stateToolCall{}
		s.calls[index] = call
	}
	if row == nil {
		call.problem = "invalid_tool_call"
		return
	}
	for key := range row {
		if key != "id" && key != "type" && key != "function" && !(stream && key == "index") {
			call.problem = "unsupported-tool-envelope"
		}
	}
	for key := range fn {
		if key != "name" && key != "arguments" {
			call.problem = "unsupported-tool-envelope"
		}
	}
	if !funcOK || (row["function"] != nil && fn == nil) {
		call.problem = "invalid_field_type"
	}
	call.metadata(&call.id, row["id"])
	call.metadata(&call.kind, row["type"])
	call.metadata(&call.name, fn["name"])
	if part == nil {
		return
	}
	if part[0] != '"' {
		call.problem = "invalid_field_type"
		return
	}
	// Join the JSON string bodies before unescaping. SSE frames can split
	// the high and low surrogate of one character, even across other calls.
	// Six escaped bytes per UTF-8 byte is the largest legal representation.
	s.escaped += len(part) - 2
	if s.escaped > 6*stateToolArgumentLimit {
		s.blocked = "tool_arguments_limit"
		return
	}
	if call.arguments == nil {
		call.arguments = []byte{'"'}
	}
	call.arguments = append(call.arguments, part[1:len(part)-1]...)
}

func (call *stateToolCall) metadata(dst *string, raw json.RawMessage) {
	if raw == nil {
		return
	}
	var text string
	if json.Unmarshal(raw, &text) != nil || text == "" {
		call.problem = "invalid_field_type"
	} else if *dst != "" && *dst != text {
		call.problem = "conflicting_metadata"
	} else {
		*dst = text
	}
}

func (s *stateToolCalls) decodeArguments() (map[string]int, map[int64]string, string) {
	ids := map[string]int{}
	arguments := map[int64]string{}
	blocked := s.blocked
	total := s.unassignedBytes
	for index, call := range s.calls {
		ids[call.id]++
		if blocked != "" || call.arguments == nil {
			continue
		}
		var text string
		json.Unmarshal(append(call.arguments, '"'), &text)
		total += len(text)
		if total > stateToolArgumentLimit {
			blocked = "tool_arguments_limit"
			continue
		}
		arguments[index] = text
	}
	return ids, arguments, blocked
}

func (s *stateToolCalls) batches() []stateBatch {
	batches, _ := s.split()
	return batches
}

// The response has one identity and argument budget across all tools.
// A memory proposal never becomes an operation in the state ledger.
func (s *stateToolCalls) split() ([]stateBatch, []rememberCandidate) {
	if s == nil || len(s.calls) == 0 && s.unassigned == "" {
		return nil, nil
	}
	ids, arguments, blocked := s.decodeArguments()
	if s.finish != "stop" && s.finish != "tool_calls" {
		blocked = cmp.Or(blocked, "terminal-not-normal")
	}
	var out []stateBatch
	var proposals []rememberCandidate
	if s.unassigned != "" {
		out = append(out, rejectedStateTool("", cmp.Or(blocked, s.unassigned)))
	}
	for _, index := range slices.Sorted(maps.Keys(s.calls)) {
		call := s.calls[index]
		source := fmt.Sprintf("tool:%d:%s", index, call.id)
		problem := cmp.Or(blocked, call.problem)
		switch {
		case problem != "":
		case call.id == "" || call.kind != "function" || call.name == "":
			problem = "invalid-tool-identity"
		case ids[call.id] > 1:
			problem = "duplicate_id"
		case call.name == "remember" && s.remember:
			if candidate, ok := parseRememberCandidate([]byte(arguments[index])); ok {
				proposals = append(proposals, candidate)
			}
			continue
		case call.name != "update_state" || s.memoryOnly:
			problem = "unknown-state-tool"
		case call.arguments == nil:
			problem = "missing_arguments"
		default:
			out = append(out, parseStateTool(source, []byte(arguments[index])))
			continue
		}
		out = append(out, rejectedStateTool(source, problem))
	}
	return out, proposals
}

func rejectedStateTool(source, code string) stateBatch {
	return stateBatch{source: source, issues: []any{storyObject{"kind": "state", "code": code, "path": ""}}}
}

func parseStateTool(source string, raw []byte) stateBatch {
	if !json.Valid(raw) {
		return rejectedStateTool(source, "invalid_arguments_json")
	}
	// Reading the one allowed member directly also rejects a second ops
	// member, which decoding into a map would silently overwrite.
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if first, _ := decoder.Token(); first != json.Delim('{') {
		return rejectedStateTool(source, "arguments_not_object")
	}
	key, _ := decoder.Token()
	var ops []any
	if key != "ops" || decoder.Decode(&ops) != nil || ops == nil || decoder.More() {
		return rejectedStateTool(source, "tool-parameters")
	}
	if !storyFinite(ops) {
		return rejectedStateTool(source, "invalid_arguments_value")
	}
	return stateBatch{source: source, ops: ops}
}
