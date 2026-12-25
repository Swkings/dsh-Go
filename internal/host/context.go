package host

import (
	"context"
	"errors"
)

// Project only what the draft uses. A handoff can also contain full patches,
// terminal output and native details that must not follow the user to another agent.
func handoffView(key string, packet fields) (fields, error) {
	source := pick(packet["source"], "key", "backendId", "sessionId", "eventCount")
	backend, _ := source["backendId"].(string)
	session, _ := source["sessionId"].(string)
	count, valid := source["eventCount"].(float64)
	if packet["v"] != float64(1) || packet["scope"] != "retained-session-log" || source["key"] != key ||
		key != backend+"/"+session || !valid || count < 0 || float64(int(count)) != count {
		return nil, errors.New("agent-invalid-handoff")
	}
	view := fields{"v": 1, "scope": packet["scope"], "source": source}
	for name, keys := range map[string][]string{
		"goals": {"objective"}, "completed": {"text"}, "todo": {"text"}, "userMessages": {"text"},
		"files": {"path", "kind"}, "verifications": {"title", "exitCode", "isError"},
	} {
		view[name] = views(packet[name], func(row fields) fields {
			entry := pick(row, keys...)
			entry["source"] = pick(row["source"], "eventIndex", "type", "seq", "itemIndex")
			return entry
		})
	}
	return view, nil
}

func inventoryView(inventory fields) fields {
	view := fields{}
	for name, keys := range map[string][]string{
		"mcpServers":       {"name", "status", "toolCount", "scope"},
		"skills":           {"name", "description", "scope"},
		"subagents":        {"name", "description"},
		"instructionFiles": {"path", "scope", "exists"},
	} {
		view[name] = views(inventory[name], func(row fields) fields { return pick(row, keys...) })
	}
	return view
}

// An instruction path is an opaque, exact string from the Host's last
// successful inventory for this live session. Never normalize or open it here.
func (ch *Channel) sessionContext(ctx context.Context, op string, args fields) (fields, error) {
	key, _ := args["key"].(string)
	if key == "" {
		return nil, errors.New("bad-request")
	}
	request := fields{"key": key}
	path, _ := args["path"].(string)
	if op == "instruction-file" || op == "instruction-file-save" {
		if path == "" {
			return nil, errors.New("bad-request")
		}
		request["path"] = path
	}
	if op == "instruction-file-save" {
		text, ok := args["text"].(string)
		if !ok {
			return nil, errors.New("bad-request")
		}
		request["text"] = text
	}
	result, err := ch.request(ctx, op, request)
	if err != nil {
		return nil, err
	}
	switch op {
	case "handoff":
		return handoffView(key, result)
	case "inventory":
		return inventoryView(result), nil
	case "instruction-file-save":
		if result["path"] != path {
			return nil, errors.New("instruction-save-unknown")
		}
		// Keep both operations on this channel. A lost reply or a failed read
		// must never reopen a different host and replay the write.
		read, err := ch.request(ctx, "instruction-file", fields{"key": key, "path": path})
		if err != nil || read["path"] != path || read["text"] != request["text"] {
			return nil, errors.New("instruction-readback-failed")
		}
		return fields{"path": path}, nil
	}
	if _, ok := result["text"].(string); !ok || result["path"] != path {
		return nil, errors.New("agent-invalid-response")
	}
	return pick(result, "path", "text"), nil
}
