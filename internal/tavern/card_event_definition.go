package tavern

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
)

type eventDefinition struct {
	defined, executable bool
	fingerprint         string
	handlers            []eventHandler
	issues              []any
}

type eventHandler struct {
	id, name string
	index    int
	once     bool
	when     any
	expect   []eventExpectation
	actions  []any
}

type eventExpectation struct {
	path   []string
	exists bool
	value  any
}

// Dart tags each value for the fingerprint, but measures the registry
// limit on the untagged JSON. Count its bytes while emitting the identity
// so a large array never needs a second, expanded tree of tags.
func writeEventIdentity(out *strings.Builder, raw any) int {
	extra := 0
	switch v := raw.(type) {
	case storyObject:
		out.WriteString(`["object",{`)
		size := 2
		for i, key := range storyKeys(v) {
			if i > 0 {
				out.WriteByte(',')
				size++
			}
			start := out.Len()
			writeStoryCanonical(out, key)
			out.WriteByte(':')
			size += out.Len() - start
			size += writeEventIdentity(out, v[key])
		}
		out.WriteString("}]")
		return size
	case []any:
		out.WriteString(`["array",[`)
		size := 2
		for i, value := range v {
			if i > 0 {
				out.WriteByte(',')
				size++
			}
			size += writeEventIdentity(out, value)
		}
		out.WriteString("]]")
		return size
	case nil:
		out.WriteString(`["null"]`)
		return 4
	case string:
		out.WriteString(`["string",`)
	case bool:
		out.WriteString(`["boolean",`)
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return writeEventIdentity(out, i)
		}
		n, _ := v.Float64()
		return writeEventIdentity(out, n)
	case float64:
		if !storyNumber(v) {
			writeStoryCanonical(out, []any{"nonfinite-number", (&storyLogic{}).text(v)})
			return 0
		}
		// Canonical integers lose the .0 and, for -0.0, the minus sign.
		if v == math.Trunc(v) && math.Abs(v) < 0x1p53 {
			extra = 2
			if v == 0 && math.Signbit(v) {
				extra++
			}
		}
		out.WriteString(`["number",`)
	case int, int64:
		out.WriteString(`["number",`)
	default:
		writeStoryCanonical(out, []any{"non-json-object", fmt.Sprintf("%T", v)})
		return 0
	}
	start := out.Len()
	writeStoryCanonical(out, raw)
	size := out.Len() - start + extra
	out.WriteByte(']')
	return size
}

func parseEventDefinition(raw, version any) eventDefinition {
	var b strings.Builder
	b.WriteString(`["object",{"eventRules":`)
	size := writeEventIdentity(&b, raw)
	b.WriteString(`,"version":`)
	writeEventIdentity(&b, version)
	b.WriteString("}]")
	d := eventDefinition{
		defined: raw != nil, issues: []any{},
		fingerprint: fmt.Sprintf("%x", sha256.Sum256([]byte(b.String()))),
	}
	if !d.defined {
		return d
	}
	invalid := func(code, path, message string) eventDefinition {
		d.issues = append(d.issues, storyIssue(code, path, message))
		return d
	}
	if !storyVersionOne(version) {
		return invalid("card_events_version", "", "Only enclosing dshgo version 1 is executable.")
	}
	obj, ok := raw.(storyObject)
	if !ok || !storyFinite(obj) {
		return invalid("card_events_shape", "", "The event registry must be a finite JSON object.")
	}
	if size > 1<<20 {
		return invalid("card_events_size", "", "The event registry exceeds 1 MiB of UTF-8 JSON.")
	}
	if !storyVersionOne(obj["v"]) {
		return invalid("card_events_version", "/v", "Only event registry version 1 is executable.")
	}
	rules, ok := obj["rules"].([]any)
	if !ok {
		return invalid("card_events_rules", "/rules", "The registry requires a rules array.")
	}
	if len(rules) > 256 {
		return invalid("card_events_rules_limit", "/rules", "A registry has at most 256 handlers; this definition is preserved without execution.")
	}
	// A broken handler only disables itself, except that even a malformed
	// declaration reserves its id and invalidates all duplicates.
	d.executable = true
	counts := map[string]int{}
	for _, raw := range rules {
		rule, _ := raw.(storyObject)
		if id, ok := rule["id"].(string); ok {
			counts[id]++
		}
	}
	for i, raw := range rules {
		rule, _ := raw.(storyObject)
		path := fmt.Sprintf("/rules/%d", i)
		handler, issue := compileEventHandler(rule, path, counts)
		if issue != nil {
			d.issues = append(d.issues, issue)
			continue
		}
		handler.index = i
		d.handlers = append(d.handlers, handler)
		d.annotations(rule, path, "id", "name", "when", "once", "expect", "do")
	}
	d.annotations(obj, "", "v", "rules")
	return d
}

func (d *eventDefinition) annotations(obj storyObject, path string, known ...string) {
	for _, key := range storyKeys(obj) {
		if slices.Contains(known, key) {
			continue
		}
		issue := storyIssue("card_event_unknown", stateChild(path, key), "Unknown handler metadata is preserved.")
		if path == "" {
			issue["code"], issue["message"] = "card_events_unknown", "Unknown registry metadata is preserved."
		}
		issue["kind"] = "unknown"
		d.issues = append(d.issues, issue)
	}
}

func compileEventHandler(rule storyObject, path string, counts map[string]int) (eventHandler, storyObject) {
	id, _ := rule["id"].(string)
	name, _ := rule["name"].(string)
	when, hasWhen := rule["when"]
	actions, hasActions := rule["do"].([]any)
	_, hasOnce := rule["once"]
	once, validOnce := rule["once"].(bool)
	if id == "" || name == "" || !hasWhen || !hasActions || hasOnce && !validOnce {
		return eventHandler{}, storyIssue("card_event_rule", path, "A handler requires nonempty id/name, when, do, and an optional boolean once.")
	}
	if counts[id] > 1 {
		return eventHandler{}, storyIssue("card_event_duplicate_id", path+"/id", "All handlers sharing this id are disabled.")
	}
	if issues := compileStoryExpression(when); len(issues) != 0 {
		issues[0]["path"] = path + "/when"
		return eventHandler{}, issues[0]
	}
	var expect []eventExpectation
	if raw, present := rule["expect"]; present {
		items, ok := raw.([]any)
		if !ok {
			return eventHandler{}, storyIssue("card_event_expect", path+"/expect", "expect must be an array.")
		}
		for i, item := range items {
			row, _ := item.(storyObject)
			pointer, isPath := row["path"].(string)
			exists, isBool := row["exists"].(bool)
			value, hasValue := row["value"]
			keys := 2
			if exists {
				keys++
			}
			if !isPath || !isBool || exists != hasValue || len(row) != keys {
				return eventHandler{}, storyIssue("card_event_expect", fmt.Sprintf("%s/expect/%d", path, i), "An expectation requires path/exists and value exactly when exists is true.")
			}
			tokens, issue := stateTokens(pointer)
			if issue != nil {
				return eventHandler{}, issue
			}
			expect = append(expect, eventExpectation{tokens, exists, storyCopy(value)})
		}
	}
	for i, item := range actions {
		action, _ := item.(storyObject)
		if !stateActionValid(action) {
			return eventHandler{}, storyIssue("card_event_action", fmt.Sprintf("%s/do/%d", path, i), "An unsupported or malformed literal action disables this handler.")
		}
	}
	return eventHandler{
		id: id, name: name, once: once, when: storyCopy(when),
		expect: expect, actions: storyCopy(actions).([]any),
	}, nil
}

// Call only when a ledger was persisted. An explicit null is invalid.
func eventRuntimeIssue(raw any) storyObject {
	const path = "/dshgoDirectorEventRuntime"
	obj, _ := raw.(storyObject)
	if !storyVersionOne(obj["version"]) {
		return storyIssue("card_event_runtime_version", path, "Existing event runtime must be an object with version 1; it is preserved without execution.")
	}
	if !storyFinite(obj) {
		return storyIssue("card_event_runtime_json", path, "Existing event runtime must contain finite JSON.")
	}
	if value, present := obj["consumed"]; present {
		rows, ok := value.([]any)
		if !ok {
			return storyIssue("card_event_runtime_consumed", path+"/consumed", "Consumed event/handler pairs must be an array.")
		}
		seen := map[[2]string]bool{}
		for _, raw := range rows {
			row, _ := raw.(storyObject)
			event, hasEvent := row["eventId"].(string)
			handler, hasHandler := row["handlerId"].(string)
			key := [2]string{event, handler}
			if !hasEvent || !hasHandler || seen[key] {
				return storyIssue("card_event_runtime_consumed", path+"/consumed", "Consumed pairs require unique string eventId/handlerId pairs.")
			}
			seen[key] = true
		}
	}
	if value, present := obj["firedHandlers"]; present {
		ids, ok := stateNames(value)
		if !ok || !stateDistinct(ids) {
			return storyIssue("card_event_runtime_fired", path+"/firedHandlers", "firedHandlers must contain unique strings.")
		}
	}
	if value, present := obj["pendingPrompts"]; present {
		rows, ok := value.([]any)
		if !ok {
			return storyIssue("card_event_runtime_pending", path+"/pendingPrompts", "pendingPrompts must be an array.")
		}
		seen := map[string]bool{}
		for _, raw := range rows {
			row, _ := raw.(storyObject)
			id, hasID := row["id"].(string)
			_, hasText := row["text"].(string)
			if !hasID || !hasText || seen[id] {
				return storyIssue("card_event_runtime_pending", path+"/pendingPrompts", "Pending prompts require unique string ids and literal string text.")
			}
			seen[id] = true
		}
	}
	return nil
}
