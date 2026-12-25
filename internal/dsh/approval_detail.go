package dsh

import (
	"cmp"
	"encoding/json"
)

// Do not expose the tool input object. Write/edit arguments may contain
// entire file contents unrelated to the decision.
type ApprovalDetail struct {
	Command     string `json:"command,omitempty"`
	Path        string `json:"path,omitempty"`
	Description string `json:"description,omitempty"`
}

type approvalCall struct {
	id, name string
	detail   *ApprovalDetail
	pet      *petApproval
}

// Tool IDs can recur. Track only unfinished calls from this session's
// current turn, by log sequence rather than a possibly recycled provider ID.
type approvalTrace struct {
	calls   map[int64]approvalCall
	pending map[string]Event
	pet     *petApprovalTrace
}

func (a *approvalTrace) match(e Event) *ApprovalDetail {
	var match approvalCall
	for _, call := range a.calls {
		if call.id != e.CallID {
			continue
		}
		if match.detail != nil || call.name != e.ToolName {
			return nil
		}
		match = call
	}
	if match.pet != nil {
		a.pet.bind(e, match.pet)
	}
	return match.detail
}

func (a *approvalTrace) host(e Event, emit func(Event)) {
	if e.Type == "approval" && e.CallID != "" {
		if a.pending == nil {
			a.pending = make(map[string]Event)
		}
		e.Approval = a.match(e)
		a.pending[e.EventID] = e
	} else if e.Type == "resolved" {
		delete(a.pending, e.EventID)
	}
	emit(e)
}

// $events may arrive before session/follow or its snapshot. Update just
// the existing card, without allowing a later call to replace its owner.
func (a *approvalTrace) refresh(emit func(Event)) {
	for id, e := range a.pending {
		detail := a.match(e)
		if detail == e.Approval {
			continue
		}
		if e.Approval != nil {
			delete(a.pending, id)
			e.Approval = nil
		} else {
			e.Approval = detail
			a.pending[id] = e
		}
		emit(e)
	}
}

func (a *approvalTrace) observe(e object, seq int64) bool {
	data := obj(e["data"])
	switch e["type"] {
	case "turn/start", "turn/end":
		for _, call := range a.calls {
			call.pet.retire()
		}
		clear(a.calls)
	case "tool/call":
		id := str(data["callId"])
		if id == "" {
			return false
		}
		if a.calls == nil {
			a.calls = make(map[int64]approvalCall)
		}
		detail := new(ApprovalDetail)
		if raw, ok := data["arguments"].(string); ok {
			// Skip potentially large write/edit bodies in the durable log.
			var args struct {
				ApprovalDetail
				FilePath string `json:"file_path"`
			}
			if json.Unmarshal([]byte(raw), &args) == nil {
				*detail = args.ApprovalDetail
				detail.Path = cmp.Or(args.FilePath, detail.Path)
			}
		} else if args := obj(data["arguments"]); args != nil {
			detail.Command = str(args["command"])
			detail.Path = cmp.Or(str(args["file_path"]), str(args["path"]))
			detail.Description = str(args["description"])
		}
		call := approvalCall{id: id, name: str(data["name"]), detail: detail}
		if a.pet != nil {
			call.pet = a.pet.observe(call, a.calls, data["arguments"])
		}
		a.calls[seq] = call
	case "tool/result":
		if obj(e["surfaceOp"])["op"] == "replace" {
			return false
		}
		msg := obj(data["message"])
		id := cmp.Or(str(msg["toolCallId"]), str(obj(msg["source"])["callId"]))
		if source := list(e["sourceEventSeqs"]); len(source) == 1 {
			if at, ok := integer(source[0]); ok && a.calls[at].id == id {
				a.calls[at].pet.retire()
				delete(a.calls, at)
			}
		} else {
			for at, call := range a.calls {
				if call.id == id {
					call.pet.retire()
					delete(a.calls, at)
				}
			}
		}
	default:
		return false
	}
	return true
}
