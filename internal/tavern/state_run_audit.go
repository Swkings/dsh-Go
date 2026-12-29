package tavern

import (
	"errors"
	"slices"
)

// Only closed operation, status and diagnostic vocabularies survive. Even
// receipt.source, conflict and clamps may contain provider IDs or old values.
type StateRunAudit struct {
	Receipts []StateRunReceipt `json:"receipts,omitempty"`
	Codes    []string          `json:"codes,omitempty"`
}

type StateRunReceipt struct {
	Actor          string   `json:"actor"`
	Op             string   `json:"op"`
	Accepted       bool     `json:"accepted"`
	Changed        bool     `json:"changed"`
	Conflict       bool     `json:"conflict,omitempty"`
	Clamps         int      `json:"clamps,omitempty"`
	Skipped        int64    `json:"skipped,omitempty"`
	Status         string   `json:"status,omitempty"`
	ActionAccepted *bool    `json:"actionAccepted,omitempty"`
	ConsumedOnce   bool     `json:"consumedOnce,omitempty"`
	Codes          []string `json:"codes,omitempty"`
}

func stateRunCodes(raw any) []string {
	var codes []string
	items, _ := raw.([]any)
	for _, item := range items {
		row, _ := item.(storyObject)
		code, _ := row["code"].(string)
		switch code {
		case "":
			continue
		case "invalid_arguments_json", "invalid_arguments_value", "missing_arguments", "invalid_field_type", "unsupported-tool-envelope",
			"arguments_not_object", "invalid_index", "incomplete-tool-arguments", "invalid-tool-identity", "duplicate_id", "tool-parameters",
			"conflicting_metadata", "invalid_tool_calls", "invalid_tool_call", "invalid_tool_response", "unknown-state-tool", "tool-not-offered",
			"terminal-interrupted", "terminal-not-normal", "tool_call_limit", "tool_arguments_limit", "operations_limit", "rule_actions_limit", "rule_effects_limit",
			"operation_shape", "session_read_only", "permission", "derived", "hidden", "unsupported_subtree", "model_capability", "model_value",
			"unknown_path", "unknown_value", "array_index", "missing_parent", "missing_source", "legacy-pointer", "pointer", "pointer_escape",
			"value_type", "value_missing", "value_json", "value_required", "value_enum", "value_additional", "value_minimum", "value_maximum",
			"value_exclusive_minimum", "value_exclusive_maximum", "value_min_items", "value_max_items", "value_min_length", "value_max_length",
			"add_number", "push_array", "remove_root", "move_ancestor", "numeric_interval", "numeric_precision", "numeric_overflow",
			"step_baseline", "step_structural", "derive_dependency", "derive_array_dependency", "derive_cycle", "candidate_invalid":
		default:
			code = "other"
		}
		if !slices.Contains(codes, code) {
			codes = append(codes, code)
		}
	}
	return codes
}

func runReceipt(kind string, item storyObject) (StateRunReceipt, bool) {
	actor, _ := item["actor"].(string)
	switch kind {
	case "state.user":
		if actor != "user" && actor != "rules" {
			return StateRunReceipt{}, false
		}
	case "state.tool":
		if actor != "model" {
			return StateRunReceipt{}, false
		}
	case "state.rules":
		if actor != "rules" {
			return StateRunReceipt{}, false
		}
	default:
		return StateRunReceipt{}, false
	}
	accepted, ok := item["accepted"].(bool)
	changed, hasChange := item["changed"].(bool)
	if !ok || !hasChange {
		return StateRunReceipt{}, false
	}
	op, _ := item["operation"].(storyObject)
	name, _ := op["op"].(string)
	clamps, _ := item["clamps"].([]any)
	r := StateRunReceipt{Actor: actor, Op: name, Accepted: accepted, Changed: changed, Clamps: len(clamps), Codes: stateRunCodes(item["issues"])}
	_, r.Conflict = item["conflict"].(storyObject)
	switch name {
	case "set", "add", "push", "remove", "move", "derive":
	case "rule":
		switch status, _ := item["status"].(string); status {
		case "matched", "not_matched", "once_skipped", "condition_error", "runtime_error":
			r.Status = status
		}
		if r.Status == "matched" {
			if accepted, ok := item["actionAccepted"].(bool); ok {
				r.ActionAccepted = &accepted
			}
			r.ConsumedOnce = item["consumedOnce"] == true
		}
	default:
		r.Op = "other"
		if n, ok := storyInt(item["skippedCount"]); ok && !accepted && item["operation"] == nil && slices.Contains(r.Codes, "operations_limit") {
			r.Skipped = n
		}
	}
	return r, true
}

func (r *AgentRun) inspectStateRun(result storyObject) {
	// Dart stores model execution separately from call-level wire errors.
	// An explicit null means no execution, even if a sibling field exists.
	source := result
	if raw, ok := result["execution"]; ok && r.Kind == "state.tool" {
		source, _ = raw.(storyObject)
	}
	var audit StateRunAudit
	switch r.Kind {
	case "state.user", "state.tool", "state.rules", "state.terminal", "state.tool_batch":
		audit.Codes = stateRunCodes(result["issues"])
	}
	receipts, _ := source["receipts"].([]any)
	for _, raw := range receipts {
		item, _ := raw.(storyObject)
		switch item["accepted"] {
		case true:
			r.Accepted++
		case false:
			r.Rejected++
		}
		if op, ok := runReceipt(r.Kind, item); ok {
			audit.Receipts = append(audit.Receipts, op)
		}
	}
	if r.Node > 0 && storyVersionOne(storyDefault(result, "version", 1)) && (len(audit.Receipts) > 0 || len(audit.Codes) > 0) {
		r.Audit = &audit
	}
}

// An active policy can protect existing rows without touching the tree.
// Use the physical anchor's ancestors, not the currently selected swipe.
func (l *Library) filterStateAudits(path string, t tree, runs []AgentRun) error {
	if !slices.ContainsFunc(runs, func(r AgentRun) bool { return r.Audit != nil }) {
		return nil
	}
	host, err := l.hostGameplay(path, t)
	if err != nil && !errors.Is(err, errDirectorProtected) {
		return err
	}
	protected := make([]bool, len(t))
	protected[0] = err != nil || host.story != nil && host.story.protected || t.protectedBranch(0)
	for i := 1; i < len(t); i++ {
		n := t[i]
		protected[i] = n.Deleted || protected[n.Parent] || n.protected(n.macroState())
	}
	for i, r := range runs {
		if r.Node == 0 || protected[r.Node] {
			runs[i].Audit = nil
		}
	}
	return nil
}
