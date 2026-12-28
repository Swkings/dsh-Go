package tavern

import (
	"regexp"
	"slices"
	"strings"
)

func stateModelWritable(node *stateSchema) bool {
	return !node.blocked && !node.hidden && !node.derived && slices.Contains(node.allowed, "model")
}

// Replacing a container could remove an unknown saved field or modify a
// protected descendant even when the container itself is writable.
func stateModelWhole(node *stateSchema, value any) bool {
	if !stateModelWritable(node) || len(node.types) == 0 || len(node.types) == 1 && node.types[0] == "null" {
		return false
	}
	if slices.Contains(node.types, "object") {
		obj, _ := value.(storyObject)
		for _, key := range node.required {
			if node.props[key] == nil {
				return false
			}
		}
		for key := range obj {
			if node.props[key] == nil {
				return false
			}
		}
		for key, child := range node.props {
			if !stateModelWhole(child, obj[key]) {
				return false
			}
		}
	}
	if slices.Contains(node.types, "array") {
		if node.items == nil || !stateModelWhole(node.items, nil) {
			return false
		}
		items, _ := value.([]any)
		for _, item := range items {
			if !stateModelWhole(node.items, item) {
				return false
			}
		}
	}
	return true
}

func stateModelOperationAllowed(node *stateSchema, op string, value any) bool {
	if !stateModelWhole(node, value) {
		return false
	}
	switch op {
	case "add":
		return slices.Contains(node.types, "number") || slices.Contains(node.types, "integer")
	case "push":
		return slices.Contains(node.types, "array") && node.items != nil
	}
	return true
}

func stateModelValue(node *stateSchema, value any) bool {
	if value == nil || !node.accepts(value, stateNumber(value)) {
		return false
	}
	switch v := value.(type) {
	case storyObject:
		if len(v) != len(node.props) {
			return false
		}
		for key, child := range node.props {
			if !stateModelValue(child, v[key]) {
				return false
			}
		}
	case []any:
		if node.items == nil {
			return false
		}
		for _, item := range v {
			if !stateModelValue(node.items, item) {
				return false
			}
		}
	default:
		return storyFinite(value)
	}
	return true
}

func stateToolObject(props storyObject, keys ...string) storyObject {
	required := make([]any, len(keys))
	for i, key := range keys {
		required[i] = key
	}
	return storyObject{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}

func stateToolDescribe(wire storyObject, node *stateSchema) {
	title, _ := node.raw["title"].(string)
	description, _ := node.raw["description"].(string)
	if title != "" && title != description {
		if description != "" {
			title += "\n"
		}
		description = title + description
	}
	if description != "" {
		wire["description"] = description
	}
}

// Only called on a whole writable subtree. Bounds stay local and guards
// must still describe historical values outside the current enum.
func stateWireValue(node *stateSchema, guard bool) storyObject {
	var branches []any
types:
	for _, kind := range node.types {
		branch := storyObject{"type": kind}
		switch kind {
		case "null":
			continue
		case "object":
			props := storyObject{}
			for key, child := range node.props {
				wire := stateWireValue(child, guard)
				if wire == nil {
					continue types
				}
				props[key] = wire
			}
			branch = stateToolObject(props, node.keys...)
		case "array":
			item := stateWireValue(node.items, guard)
			if item == nil {
				continue
			}
			branch["items"] = item
		default:
			if !guard && node.enum != nil {
				typ := stateSchema{types: []string{kind}}
				var values []any
				for _, v := range node.enum {
					if scalar, ok := publicState(&typ, v); ok {
						values = append(values, scalar)
					}
				}
				if len(values) == 0 {
					continue
				}
				branch["enum"] = values
			}
		}
		branches = append(branches, branch)
	}
	if len(branches) == 0 {
		return nil
	}
	wire := storyObject{"anyOf": branches}
	if len(branches) == 1 {
		wire = branches[0].(storyObject)
	}
	stateToolDescribe(wire, node)
	return wire
}

// A nil segment is an array index. Match the same segments locally without
// compiling a regular expression from user-defined property names.
type stateToolPath []*string

const stateIndexPattern = `(?:0|[1-9][0-9]*)`

var stateToolIndex = regexp.MustCompile("^" + stateIndexPattern + "$")

func (p stateToolPath) matches(tokens []string, move bool) bool {
	if len(p) != len(tokens) {
		return false
	}
	for i, key := range p {
		if key == nil {
			if !stateToolIndex.MatchString(tokens[i]) && !(move && i == len(p)-1 && tokens[i] == "-") {
				return false
			}
		} else if *key != tokens[i] {
			return false
		}
	}
	return true
}

func (p stateToolPath) wire(move bool) storyObject {
	var path strings.Builder
	pattern := slices.Contains(p, nil)
	for i, key := range p {
		path.WriteByte('/')
		switch {
		case key == nil && move && i == len(p)-1:
			path.WriteString(`(?:0|[1-9][0-9]*|-)`)
		case key == nil:
			path.WriteString(stateIndexPattern)
		case pattern:
			path.WriteString(regexp.QuoteMeta(stateEscapes.Replace(*key)))
		default:
			path.WriteString(stateEscapes.Replace(*key))
		}
	}
	if pattern {
		return storyObject{"type": "string", "pattern": "^" + path.String() + "$"}
	}
	return storyObject{"type": "string", "enum": []any{path.String()}}
}

type stateToolPlan struct {
	tool   storyObject
	issues []any
	caps   map[string][]stateToolPath
}

func (plan stateToolPlan) allows(op, path string) bool {
	tokens, err := stateTokens(path)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(plan.caps[op], func(p stateToolPath) bool {
		return p.matches(tokens, op == "move")
	})
}

func stateToolBranches(node *stateSchema, path stateToolPath, op string, wire, guard storyObject) []any {
	if op == "remove" && len(path) == 0 || !stateModelOperationAllowed(node, op, nil) {
		return nil
	}
	switch op {
	case "add":
		wire = storyObject{"type": "number"}
	case "push":
		wire = stateWireValue(node.items, false)
		if wire == nil {
			return nil
		}
	case "move":
		wire = storyObject{"type": "string", "pattern": `^(?:/(?:[^~/]|~[01])*)*$`}
	}
	target := path.wire(op == "move")
	stateToolDescribe(target, node)
	var branches []any
	for _, guarded := range []bool{false, true} {
		props := storyObject{
			"op":   storyObject{"type": "string", "enum": []any{op}},
			"path": target,
			"why":  storyObject{"type": "string"},
		}
		keys := []string{"op", "path"}
		if op != "remove" {
			props["value"] = wire
			keys = append(keys, "value")
		}
		keys = append(keys, "why")
		if guarded {
			props["from"] = guard
			keys = append(keys, "from")
		}
		branches = append(branches, stateToolObject(props, keys...))
	}
	return branches
}

func stateModelPlan(root *stateSchema, value any, exists bool) stateToolPlan {
	if root == nil || root.blocked {
		return stateToolPlan{}
	}
	var instances []stateInstance
	if exists {
		stateWalk(root, value, false, func(item stateInstance) { instances = append(instances, item) })
	}
	var branches, issues []any
	caps := map[string][]stateToolPath{}
	offer := func(node *stateSchema, path stateToolPath) {
		// One array pattern authorizes every matching row, including future
		// indices. One protected instance must suppress the whole operation.
		if !stateModelWhole(node, nil) || slices.ContainsFunc(instances, func(item stateInstance) bool {
			return path.matches(item.tokens, false) && !stateModelWhole(node, item.value)
		}) {
			return
		}
		set := stateWireValue(node, false)
		if set == nil {
			return
		}
		guard := stateWireValue(node, true)
		for _, op := range []string{"set", "add", "push", "remove", "move"} {
			pair := stateToolBranches(node, path, op, set, guard)
			if len(pair) == 0 {
				continue
			}
			branches = append(branches, pair...)
			if len(branches) > 2048 {
				return
			}
			caps[op] = append(caps[op], path)
		}
	}
	var visit func(*stateSchema, stateToolPath, string)
	visit = func(node *stateSchema, path stateToolPath, schemaPath string) {
		if !stateModelWritable(node) || len(branches) > 2048 {
			return
		}
		if slices.Contains(node.types, "null") {
			issue := storyIssue("strict_nullable", schemaPath, "Strict tools expose only supported non-null branches; null remains available to explicit local edits.")
			issue["kind"] = "unsupported"
			issues = append(issues, issue)
		}
		offer(node, path)
		path = path[:len(path):len(path)]
		if slices.Contains(node.types, "object") {
			for _, key := range node.keys {
				visit(node.props[key], append(path, &key), stateChild(schemaPath+"/properties", key))
			}
		}
		if slices.Contains(node.types, "array") && node.items != nil {
			visit(node.items, append(path, nil), schemaPath+"/items")
		}
	}
	visit(root, nil, "/schema")
	limit := func(message string) stateToolPlan {
		return stateToolPlan{issues: append(issues, storyIssue("strict_limit", "", message))}
	}
	if len(branches) > 2048 {
		return limit("Strict tool exceeds 2048 operation branches; no partial tool is exposed.")
	}
	if len(branches) == 0 {
		return stateToolPlan{issues: issues}
	}
	items := storyObject{"anyOf": []any{}}
	params := stateToolObject(storyObject{"ops": storyObject{"type": "array", "items": items}}, "ops")
	tool := storyObject{"type": "function", "function": storyObject{
		"name":        "update_state",
		"description": "Apply explicit state operations. Each operation is validated atomically.",
		"strict":      true,
		"parameters":  params,
	}}
	// Large enums repeat across operations. Count one branch at a time
	// so an oversized tool never needs to be serialized in full.
	envelope, _ := directJSON(tool)
	size := len(envelope) - 1 // no comma before the first branch
	for _, branch := range branches {
		text, _ := directJSON(branch)
		size += len(text) + 1
		if size > 256*1024 {
			return limit("Strict tool exceeds 256 KiB UTF-8; no partial tool is exposed.")
		}
	}
	items["anyOf"] = branches
	return stateToolPlan{tool: tool, issues: issues, caps: caps}
}

func stateTool(definition storyObject, value any, exists, strict bool) (tool storyObject, issues []any) {
	raw, ok := definition["schema"]
	if !ok {
		return nil, nil
	}
	var c stateSchemaCompiler
	root := c.compile(raw, "/schema", 0)
	if c.limit != nil {
		issues = append(issues, c.limit)
	}
	issues = append(issues, c.issues...)
	if root == nil || root.blocked {
		// Both StateDefinition and its unavailable model plan report these issues.
		return nil, append(issues, issues...)
	}
	var session stateSession
	session.compileRules(definition)
	issues = append(issues, session.Issues...)
	plan := stateModelPlan(root, value, exists)
	if plan.tool != nil && !strict {
		delete(plan.tool["function"].(storyObject), "strict")
	}
	return plan.tool, append(issues, plan.issues...)
}
