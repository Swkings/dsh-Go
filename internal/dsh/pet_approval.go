package dsh

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

// This projection is private to the authenticated follow and never attached
// to an Event or ApprovalDetail sent to the web view.
type petApprovalTrace struct {
	client *Client
	ctx    context.Context
	seen   map[string]bool
}

type petApproval struct {
	ctx    context.Context
	cancel context.CancelFunc
	text   string
	handle string
}

func (p *petApproval) retire() {
	if p != nil {
		p.cancel()
	}
}

func (a *petApprovalTrace) observe(call approvalCall, active map[int64]approvalCall, args any) *petApproval {
	if a.seen[call.id] {
		for _, prior := range active {
			if prior.id == call.id {
				prior.pet.retire()
			}
		}
		return nil
	}
	a.seen[call.id] = true
	text := petApprovalText(call.name, args)
	if text == "" {
		return nil
	}
	ctx, cancel := context.WithCancel(a.ctx)
	return &petApproval{ctx: ctx, cancel: cancel, text: text}
}

// Both sides of the binding are single-use. Neither a replayed waterfall
// nor a replacement follow can silently assign a different tool to a button.
func (a *petApprovalTrace) bind(e Event, p *petApproval) {
	if p.handle == e.EventID {
		return
	}
	if p.handle != "" {
		p.retire()
		return
	}
	p.handle = e.EventID
	a.client.mu.Lock()
	m := a.client.mux
	a.client.mu.Unlock()
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for wire, request := range m.pending {
		if request.EventID == e.EventID && request.SessionID == e.SessionID {
			if request.pet != nil {
				request.pet.retire()
				return
			}
			request.pet = p
			m.pending[wire] = request
			return
		}
	}
}

func petApprovalText(name string, value any) string {
	var field string
	switch name {
	case "bash", "pwsh":
		field = "command"
	case "write", "edit", "str_replace_editor":
		field = "file_path"
	case "web_fetch":
		field = "url"
	default:
		return ""
	}
	args := obj(value)
	raw, original := value.(string)
	if original {
		if !petFits(name+" "+raw, 120) || !json.Valid([]byte(raw)) {
			return ""
		}
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		if dec.Decode(&args) != nil {
			return ""
		}
	} else {
		if !petObjectFits(args) {
			return ""
		}
		var out strings.Builder
		enc := json.NewEncoder(&out)
		enc.SetEscapeHTML(false)
		if enc.Encode(args) != nil {
			return ""
		}
		raw = strings.TrimSuffix(out.String(), "\n")
		if !petFits(name+" "+raw, 120) {
			return ""
		}
	}
	if field == "file_path" && args[field] == nil {
		field = "path"
	}
	if strings.TrimSpace(str(args[field])) == "" {
		return ""
	}
	// Display the original JSON exactly. Inspect decoded keys and values too:
	// escapes may disguise a secret, a direction mark, or a duplicate key.
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	if !petJSONSafe(dec) {
		return ""
	}
	return name + " " + raw
}

// The mux has already decoded object arguments through float64. Keep numeric
// parameters only in the original string form, where their spelling survives.
// Avoid re-encoding large file bodies for an overlay that cannot fit them.
func petObjectFits(value any) bool {
	switch v := value.(type) {
	case string:
		return len(v) <= 120*utf8.UTFMax
	case []any:
		if len(v) > 120 {
			return false
		}
		for _, x := range v {
			if !petObjectFits(x) {
				return false
			}
		}
	case object:
		if len(v) > 120 {
			return false
		}
		for k, x := range v {
			if !petObjectFits(k) || !petObjectFits(x) {
				return false
			}
		}
	case nil, bool:
	default:
		return false
	}
	return true
}

// The input has already passed json.Valid or came from json.Encoder.
func petJSONSafe(dec *json.Decoder) bool {
	token, _ := dec.Token()
	switch v := token.(type) {
	case string:
		return !privacy.UnsafeLabel(v)
	case json.Delim:
		var seen map[string]bool
		if v == '{' {
			seen = make(map[string]bool)
		}
		for dec.More() {
			if seen != nil {
				key, _ := dec.Token()
				name := key.(string)
				if seen[name] || privacy.UnsafeLabel(name+":") {
					return false
				}
				seen[name] = true
			}
			if !petJSONSafe(dec) {
				return false
			}
		}
		dec.Token()
	}
	return true
}
