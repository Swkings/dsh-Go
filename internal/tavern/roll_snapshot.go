package tavern

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
)

var (
	errRollBudget   = errors.New("tavern/roll-budget")
	errRollProtocol = errors.New("tavern/roll-protocol")
)

// Only a request offering roll can replay an assistant envelope. Never
// reconstruct it from the chat history or the macro-expanded visible answer.
type rollSnapshot struct {
	assistant, seen, invalid bool
	priorText                bool
	content, stringContent   bool
	reasoning                map[string]*strings.Builder
}

func (a *rollSnapshot) observe(m fields) {
	for key, raw := range m {
		switch key {
		case "role":
			if storyJSON(raw) != "assistant" {
				a.invalid = true
			}
			a.assistant = true
		case "content":
			a.content = true
			a.stringContent = a.stringContent || raw[0] == '"'
		case "reasoning", "reasoning_content":
			if a.reasoning == nil {
				a.reasoning = make(map[string]*strings.Builder)
			}
			if string(raw) == "null" {
				if _, seen := a.reasoning[key]; !seen {
					a.reasoning[key] = nil
				}
				continue
			}
			var delta string
			if json.Unmarshal(raw, &delta) != nil {
				a.invalid = true
				continue
			}
			if a.reasoning[key] == nil {
				a.reasoning[key] = new(strings.Builder)
			}
			a.reasoning[key].WriteString(delta)
		case "tool_calls":
		default:
			a.invalid = true
		}
	}
}

type replayCall struct {
	index          int
	id, name, args string
}

// Check the complete batch before the first durable draw. An otherwise
// valid die cannot be replayed if a sibling lost its original identity.
func (s *stateToolCalls) replay(request int, content string) (storyObject, []replayCall, error) {
	a := s.snapshot
	if request >= 4 {
		return nil, nil, errRollBudget
	}
	if !a.assistant || a.invalid || s.unassigned != "" || s.finish != "stop" && s.finish != "tool_calls" {
		return nil, nil, errRollProtocol
	}
	ids, arguments, blocked := s.decodeArguments()
	if blocked != "" {
		return nil, nil, errRollProtocol
	}
	message := storyObject{"role": "assistant"}
	if a.stringContent {
		message["content"] = content
	} else if a.content {
		message["content"] = nil
	}
	for key, value := range a.reasoning {
		if value == nil {
			message[key] = nil
		} else {
			message[key] = value.String()
		}
	}
	var calls []replayCall
	var wire []storyObject
	for _, index := range slices.Sorted(maps.Keys(s.calls)) {
		c := s.calls[index]
		if c.problem != "" || c.id == "" || ids[c.id] != 1 || c.kind != "function" || c.name == "" || c.arguments == nil || int64(int(index)) != index {
			return nil, nil, errRollProtocol
		}
		calls = append(calls, replayCall{int(index), c.id, c.name, arguments[index]})
		wire = append(wire, storyObject{"id": c.id, "type": "function", "function": storyObject{"name": c.name, "arguments": arguments[index]}})
	}
	message["tool_calls"] = wire
	return message, calls, nil
}
