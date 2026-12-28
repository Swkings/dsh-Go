package tavern

import (
	"encoding/json"
	"fmt"
	"slices"
)

type stateResult struct {
	Value, Runtime                                                   any
	PackRuntime                                                      json.RawMessage `json:"-"`
	ValueExists, RuntimeExists, Valid, Changed, Initialized, Applied bool
	Changes, Receipts, Effects, Issues                               []any
}

type stateSession struct {
	stateResult
	rules                    []stateRule
	active                   packRuleSources
	packRuntime              storyObject
	plan                     stateToolPlan
	originalRuntime          any
	hadRuntime               bool
	root                     *stateSchema
	baseline                 any
	baselineExists, readOnly bool
	operations               int
	actionCount, effectBytes int
	ruleLimit                bool
	writes                   []stateWriter
	structural               map[string]bool
}

func stateRuntimeIssue(runtime any) storyObject {
	const path = "/dshgoStateRuntime"
	ledger, _ := runtime.(storyObject)
	if !storyVersionOne(ledger["version"]) {
		return storyIssue("runtime_version", path, "Existing runtime must be an object with version 1; the session is read-only.")
	}
	if !storyFinite(runtime) {
		return storyIssue("runtime_json", path, "Runtime must contain finite JSON; the session is read-only.")
	}
	if raw, ok := ledger["firedRules"]; ok {
		fired, ok := raw.([]any)
		if !ok || slices.ContainsFunc(fired, func(item any) bool { _, ok := item.(string); return !ok }) {
			return storyIssue("runtime_fired_rules", path+"/firedRules", "Existing firedRules must be an array of strings; the session is read-only.")
		}
	}
	if raw, ok := ledger["pendingPrompts"]; ok {
		prompts, ok := raw.([]any)
		if !ok {
			return storyIssue("runtime_pending_prompts", path+"/pendingPrompts", "Existing pendingPrompts must be an array; the session is read-only.")
		}
		seen := map[string]bool{}
		for _, item := range prompts {
			prompt, _ := item.(storyObject)
			id, hasID := prompt["id"].(string)
			_, hasText := prompt["text"].(string)
			if !hasID || !hasText || seen[id] {
				return storyIssue("runtime_pending_prompts", path+"/pendingPrompts", "Pending prompts require unique string ids and string text; the session is read-only.")
			}
			seen[id] = true
		}
	}
	return nil
}

// The caller owns publication. A rejected manual edit can still return a
// valid preview of defaults, so only Applied authorizes saving that preview.
func applyState(definition storyObject, value any, exists bool, runtime any, hasRuntime bool, ops []any, actor string) stateResult {
	s := startStateSession(definition, value, exists, runtime, hasRuntime)
	accepted := s.apply(ops, actor, actor)
	// A completed no-tool reply still runs derive and rules. A rejected user
	// edit cannot trigger either, even when the existing state is valid.
	return s.finish(accepted || actor == "model")
}

func newStateSession(value any, exists bool, runtime any, hasRuntime bool) *stateSession {
	s := &stateSession{structural: map[string]bool{}, originalRuntime: runtime, hadRuntime: hasRuntime}
	s.Value, s.ValueExists = storyCopy(value), exists
	s.Runtime, s.RuntimeExists = storyCopy(runtime), hasRuntime
	s.Receipts, s.Effects, s.Issues = []any{}, []any{}, []any{}
	return s
}

func startStateSession(definition storyObject, value any, exists bool, runtime any, hasRuntime bool) *stateSession {
	s := newStateSession(value, exists, runtime, hasRuntime)
	if raw, ok := definition["schema"]; ok {
		var compiler stateSchemaCompiler
		s.root = compiler.compile(raw, "/schema", 0)
		if compiler.limit != nil {
			s.Issues = append(s.Issues, compiler.limit)
			s.root = nil
		}
		s.Issues = append(s.Issues, compiler.issues...)
		if s.root != nil && !s.root.blocked {
			s.rules = s.compileRules(definition)
		}
	}
	return s.initialize(definition)
}

func (s *stateSession) initialize(definition storyObject) *stateSession {
	s.readOnly = s.readOnly || s.root == nil || s.root.blocked
	if s.RuntimeExists {
		if issue := stateRuntimeIssue(s.Runtime); issue != nil {
			s.Issues = append(s.Issues, issue)
			s.readOnly = true
		}
	}
	if !s.ValueExists && !s.readOnly {
		initial, ok, issues := stateInitial(s.root, definition)
		if ok {
			s.Value, s.ValueExists, s.Initialized = initial, true, true
		} else {
			s.Issues = append(s.Issues, issues...)
		}
	}
	s.baseline, s.baselineExists = storyCopy(s.Value), s.ValueExists
	return s
}

func (s *stateSession) finish(settle bool) stateResult {
	return s.finishTurn(settle, nil, "")
}

func (s *stateSession) finishTurn(settle bool, events *eventTurn, invocation string) stateResult {
	valid := !s.readOnly
	if settle && valid && s.ValueExists {
		valid = s.recalculate()
		if valid {
			s.runRules(s.rules)
			events.apply(s, invocation)
		}
	}
	s.Changes = s.changes()
	if s.root != nil && !s.root.blocked {
		var issues []any
		if s.ValueExists {
			issues = stateValidate(s.root, s.Value)
		} else {
			issues = []any{storyIssue("value_missing", "", "The state value is missing.")}
		}
		for _, issue := range issues {
			if !slices.ContainsFunc(s.Issues, func(other any) bool { return stateEqual(issue, other) }) {
				s.Issues = append(s.Issues, issue)
			}
		}
		valid = valid && len(issues) == 0
	}
	s.Valid = valid && s.ValueExists
	s.Applied = s.Valid && settle
	s.Changed = s.Initialized || s.baselineExists != s.ValueExists || !stateEqual(s.baseline, s.Value) ||
		s.hadRuntime != s.RuntimeExists || !stateEqual(s.originalRuntime, s.Runtime) || s.PackRuntime != nil
	return s.stateResult
}

func (s *stateSession) receipt(actor, source string, op any, accepted, changed bool, c stateCandidate) storyObject {
	if c.Clamps == nil {
		c.Clamps = []any{}
	}
	if c.Issues == nil {
		c.Issues = []any{}
	}
	row := storyObject{
		"index": len(s.Receipts), "source": source, "actor": actor,
		"operation": stateAudit(op), "accepted": accepted, "changed": changed,
		"conflict": c.Conflict, "clamps": c.Clamps, "issues": c.Issues,
	}
	s.Receipts = append(s.Receipts, row)
	s.Issues = append(s.Issues, c.Issues...)
	return row
}

func (s *stateSession) apply(ops []any, actor, source string) bool {
	accepted := false
	for i, op := range ops {
		if s.operations >= 256 {
			left := len(ops) - i
			issue := storyIssue("operations_limit", "", fmt.Sprintf("%d remaining operations were not executed; invocation limit is 256.", left))
			receipt := s.receipt(actor, source, nil, false, false, stateCandidate{Issues: []any{issue}})
			receipt["skippedCount"] = left
			break
		}
		s.operations++
		var c stateCandidate
		if s.readOnly {
			c.Issues = []any{storyIssue("session_read_only", "", "Definition or runtime is not executable; the original state is preserved.")}
		} else {
			c = s.write(actor, op)
		}
		if len(c.Issues) != 0 {
			s.receipt(actor, source, op, false, false, c)
			continue
		}
		why := op.(storyObject)["why"].(string)
		for _, raw := range stateDifference(s.Value, c.Direct, s.ValueExists, true, nil) {
			path, _ := stateTokens(raw.(storyObject)["path"])
			s.writes = append(s.writes, stateWriter{path, actor, why})
		}
		s.recordDerived(c)
		for _, path := range c.Structural {
			s.structural[path] = true
		}
		changed := !s.ValueExists || !stateEqual(s.Value, c.Value)
		s.Value, s.ValueExists = c.Value, true
		s.receipt(actor, source, op, true, changed, c)
		accepted = true
	}
	return accepted
}

func (s *stateSession) recalculate() bool {
	var c stateCandidate
	next := stateDerive(s.root, storyCopy(s.Value), s.baseline, false, &c)
	if len(c.Issues) == 0 {
		c.Issues = stateValidate(s.root, next)
	}
	if len(c.Issues) == 0 {
		if issue := stateSteps(s.root, next, s.baseline); issue != nil {
			c.Issues = []any{issue}
		}
	}
	op := storyObject{"op": "derive"}
	if len(c.Issues) != 0 {
		s.receipt("rules", "rules", op, false, false, stateCandidate{Issues: c.Issues})
		return false
	}
	s.Value = next
	s.recordDerived(c)
	if len(c.Derived) > 0 || len(c.Clamps) > 0 {
		s.receipt("rules", "rules", op, true, len(c.Derived) > 0, c)
	}
	return true
}
