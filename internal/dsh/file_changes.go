package dsh

import (
	"cmp"
	"encoding/json"
	"strings"
)

// Each successful operation is attached to its durable result, never to a
// draft or pending call. The UI can then group by path across loaded pages.
type FileChange struct {
	Path    string     `json:"path"`
	Created bool       `json:"created"`
	Turn    int64      `json:"turn,omitempty"`
	Hunks   []DiffHunk `json:"hunks"`
}

type DiffHunk struct {
	OldStart int64    `json:"oldStart,omitempty"`
	NewStart int64    `json:"newStart,omitempty"`
	Lines    []string `json:"lines"`
}

func toolCallID(msg object) string {
	return cmp.Or(str(msg["toolCallId"]), str(obj(msg["source"])["callId"]))
}

type fileCall struct {
	id, name   string
	turn, step int64
	args       any
	denied     bool
}

// Keep inputs only until the result arrives. Each follow/snapshot or history
// page owns its trace, so a reused provider ID cannot cross conversations.
type fileTrace struct {
	created   string // A confirmed creation can have a path but no diff or display text.
	calls     map[int64]*fileCall
	approvals map[string]*fileCall
	known     map[string]*fileWindow
}

func (f *fileTrace) find(id string, refs []any) (int64, *fileCall) {
	if len(refs) > 0 {
		at, ok := integer(refs[0])
		if call := f.calls[at]; len(refs) == 1 && ok && call != nil && call.id == id {
			return at, call
		}
		return 0, nil
	}
	// Legacy Hosts omitted sourceEventSeqs. An ambiguous result cannot
	// authorize displaying either call's arguments.
	var found *fileCall
	var at int64
	for index, call := range f.calls {
		if call.id != id {
			continue
		}
		if found != nil {
			return 0, nil
		}
		at, found = index, call
	}
	return at, found
}

func (f *fileTrace) message(e object, seq int64) *Message {
	f.created = ""
	m := durableMessage(e, seq)
	data := obj(e["data"])
	switch e["type"] {
	case "turn/start", "turn/end":
		*f = fileTrace{}
	case "tool/call":
		id, name := str(data["callId"]), str(data["name"])
		if id == "" {
			break
		}
		if f.calls == nil {
			f.calls = make(map[int64]*fileCall)
		}
		turn, _ := integer(data["turn"])
		step, _ := integer(data["step"])
		call := &fileCall{id: id, name: name, turn: turn, step: step}
		switch name {
		case "write", "edit", "read", "str_replace_editor":
			call.args = data["arguments"]
		}
		f.calls[seq] = call
	case "approval/asked":
		if _, call := f.find(str(data["callId"]), nil); call != nil {
			if f.approvals == nil {
				f.approvals = make(map[string]*fileCall)
			}
			f.approvals[str(data["id"])] = call
		}
	case "approval/decided":
		id := str(data["id"])
		if call := f.approvals[id]; call != nil {
			call.denied = data["outcome"] != "allowed-once"
			delete(f.approvals, id)
		}
	case "tool/result":
		if e["surfaceOp"] == "replace" || obj(e["surfaceOp"])["op"] == "replace" {
			break
		}
		msg := obj(data["message"])
		refs := list(e["sourceEventSeqs"])
		if e["sourceEventSeqs"] != nil && len(refs) != 1 {
			break
		}
		at, call := f.find(toolCallID(msg), refs)
		turn, _ := integer(data["turn"])
		step, _ := integer(data["step"])
		if call == nil || (turn != 0 && call.turn != 0 && turn != call.turn) || (step != 0 && call.step != 0 && step != call.step) {
			break
		}
		delete(f.calls, at)
		if call.denied || data["error"] != nil || msg["isError"] != nil && msg["isError"] != false {
			if m != nil {
				m.ToolFailed = true
			}
			break
		}
		meta := obj(data["meta"])
		// Both projections require the same unambiguous, successful tool call.
		ensureMessage := func() *Message {
			if m == nil {
				timestamp, _ := integer(e["time"])
				m = &Message{Role: "tool", Seq: seq, Time: timestamp, ToolCallID: call.id}
			}
			return m
		}
		if view := readOnlyPluginView(meta["dsh-go/view"], nil, "toolCard"); view != nil {
			ensureMessage().ToolView = view
		}
		if call.name == "bash" || call.name == "pwsh" {
			// A successful shell command might have rewritten any file.
			clear(f.known)
			break
		}
		if call.name == "write" && meta["operation"] == "create" {
			f.created = createdPath(meta, "")
		}
		if call.args == nil {
			break
		}
		var text string
		if m != nil {
			text = m.Text
		}
		if change := f.change(call, meta, text); change != nil {
			ensureMessage().FileChange = change
		}
	}
	return m
}

func (f *fileTrace) change(call *fileCall, meta object, text string) *FileChange {
	args := obj(call.args)
	if raw, ok := call.args.(string); ok && json.Unmarshal([]byte(raw), &args) != nil {
		return nil
	}
	path := cmp.Or(str(args["file_path"]), str(args["path"]))
	key := strings.TrimSpace(path)
	for strings.HasPrefix(key, "./") {
		key = key[2:]
	}
	key = strings.TrimPrefix(key, "/root/workspace/")
	if key == "" || strings.ContainsAny(path, "\r\n\x00") {
		return nil
	}
	if f.known == nil {
		f.known = make(map[string]*fileWindow)
	}
	window := f.known[key]
	var created, whole bool
	var after, editor string
	switch call.name {
	case "read":
		if read := readWindow(meta, text); read != nil {
			f.known[key] = read
		}
		return nil
	case "write":
		created = meta["operation"] == "create"
		after, whole = args["content"].(string)
	case "str_replace_editor":
		editor = str(args["command"])
		switch editor {
		case "create":
			created = true
			after, whole = args["file_text"].(string)
		case "str_replace", "insert":
		default:
			return nil
		}
	}
	change := &FileChange{Path: path, Created: created, Turn: call.turn}
	if created {
		f.created = createdPath(meta, path)
	}
	if whole {
		f.known[key] = &fileWindow{start: 1, lines: contentLines(after)}
	}
	if !created {
		if blocks := changeBlocks(call.name, editor, args, meta); len(blocks) > 0 {
			var tracked bool
			change.Hunks, tracked = window.place(blocks)
			if !tracked {
				if whole {
					f.known[key].placeAfter(blocks, change.Hunks)
				} else {
					delete(f.known, key)
				}
			}
			return change
		}
		if editor == "insert" {
			if inserted, ok := args["new_str"].(string); ok {
				hunk := DiffHunk{Lines: addedLines(inserted)}
				if line, ok := integer(args["insert_line"]); ok && line >= 0 {
					hunk.NewStart = line + 1
				}
				if !window.insert(hunk.NewStart, inserted) {
					delete(f.known, key)
				}
				change.Hunks = []DiffHunk{hunk}
				return change
			}
		}
	}
	if !whole {
		delete(f.known, key)
		return nil
	}
	hunk := DiffHunk{Lines: addedLines(after)}
	if created {
		hunk.NewStart = 1
	}
	change.Hunks = []DiffHunk{hunk}
	return change
}
