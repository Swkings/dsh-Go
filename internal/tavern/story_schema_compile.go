package tavern

import "slices"

type stateSchemaCompiler struct {
	nodes  int
	issues []any
	limit  storyObject
}

func (c *stateSchemaCompiler) compile(value any, path string, depth int) *stateSchema {
	return c.child(value, path, depth, &stateSchema{allowed: []string{"model", "rules", "user"}})
}

func (c *stateSchemaCompiler) child(value any, path string, depth int, parent *stateSchema) *stateSchema {
	c.nodes++
	if c.nodes > 2048 || depth > 64 {
		c.limit = storyIssue("schema_limit", path, "Schema exceeds 2048 nodes or depth 64.")
		return nil
	}
	raw, ok := value.(storyObject)
	if !ok {
		c.issues = append(c.issues, storyIssue("schema_shape", path, "A schema node must be an object."))
		return &stateSchema{blocked: true, hidden: parent.hidden}
	}
	node := &stateSchema{raw: raw, allowed: parent.allowed, hidden: parent.hidden, blocked: parent.blocked}
	issue := func(kind, code, key, message string) {
		if kind != "unknown" {
			node.blocked = true
		}
		record := storyIssue(code, stateChild(path, key), message)
		record["kind"] = kind
		c.issues = append(c.issues, record)
	}
	invalid := func(key, message string) { issue("invalid", "schema_definition", key, message) }
	if by, present := raw["x-dsh-by"]; present {
		names, ok := stateNames(by, "model", "rules", "user")
		node.allowed = nil
		if !ok {
			issue("invalid", "schema_permission", "x-dsh-by", "Permissions must be an array of actor names.")
		} else {
			for _, actor := range parent.allowed {
				if slices.Contains(names, actor) {
					node.allowed = append(node.allowed, actor)
				}
			}
		}
	}
	if hidden, present := raw["x-dsh-hidden"]; present {
		node.hidden = node.hidden || hidden != false
		if _, ok := hidden.(bool); !ok {
			issue("invalid", "schema_hidden", "x-dsh-hidden", "Hidden must be boolean.")
		}
	}
	for _, key := range storyKeys(raw) {
		switch key {
		case "$ref", "$dynamicRef", "$recursiveRef", "allOf", "anyOf", "oneOf", "not", "if", "then", "else", "pattern", "patternProperties",
			"additionalItems", "prefixItems", "contains", "minContains", "maxContains", "uniqueItems", "multipleOf", "minProperties",
			"maxProperties", "propertyNames", "dependentRequired", "dependentSchemas", "dependencies", "unevaluatedProperties",
			"unevaluatedItems", "format", "contentSchema":
			issue("unsupported", "schema_unsupported", key, "Constraint is preserved but not executed; this subtree is not writable.")
		case "type", "properties", "items", "required", "additionalProperties", "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum",
			"enum", "default", "description", "title", "minItems", "maxItems", "minLength", "maxLength", "x-dsh-step", "x-dsh-by", "x-dsh-hidden",
			"x-dsh-show", "x-dsh-pin", "x-dsh-derive":
		default:
			issue("unknown", "schema_unknown", key, "Unknown annotation is preserved without execution.")
		}
	}
	props, hasProps := raw["properties"]
	items, hasItems := raw["items"]
	if t, present := raw["type"]; present {
		if _, ok := t.(string); ok {
			t = []any{t}
		}
		names, ok := stateNames(t, "object", "array", "string", "number", "integer", "boolean", "null")
		if !ok || len(names) == 0 {
			invalid("type", "type must name one or more supported JSON types.")
		} else {
			node.types = names
			if !stateDistinct(names) {
				invalid("type", "Duplicate types are not valid.")
			}
		}
	} else if hasProps && hasItems {
		invalid("type", "properties and items cannot infer two different root types.")
	} else if hasProps {
		node.types = []string{"object"}
	} else if hasItems {
		node.types = []string{"array"}
	}
	if required, present := raw["required"]; present {
		names, ok := stateNames(required)
		if !ok || !stateDistinct(names) {
			invalid("required", "required must be an array of distinct strings.")
		} else {
			node.required = names
		}
	}
	if additional, present := raw["additionalProperties"]; present {
		allowed, ok := additional.(bool)
		if !ok {
			invalid("additionalProperties", "Only boolean additionalProperties is supported.")
		}
		node.closed = !allowed
	}
	node.compileBounds(raw, invalid)
	if enum, present := raw["enum"]; present {
		values, ok := enum.([]any)
		if !ok || len(values) == 0 || !storyFinite(values) {
			invalid("enum", "enum must be a nonempty finite JSON array.")
		} else {
			node.enum = values
			for i, item := range values {
				if slices.ContainsFunc(values[:i], func(other any) bool { return stateEqual(other, item) }) {
					invalid("enum", "enum entries must be distinct.")
					break
				}
			}
		}
	}
	for _, key := range []string{"description", "title"} {
		if val, present := raw[key]; present {
			if _, ok := val.(string); !ok {
				issue("unknown", "schema_annotation", key, "Text annotation is preserved but not used.")
			}
		}
	}
	if pin, present := raw["x-dsh-pin"]; present {
		if _, ok := pin.(bool); !ok {
			issue("unknown", "schema_pin", "x-dsh-pin", "Pin must be boolean; raw annotation is preserved.")
		}
	}
	if show, present := raw["x-dsh-show"]; present && !stateDisplayHint(show) {
		issue("unknown", "schema_show", "x-dsh-show", "Unknown display hint is preserved for the UI.")
	}
	if expr, present := raw["x-dsh-derive"]; present {
		node.derived = true
		node.derivePath = path + "/x-dsh-derive"
		for _, problem := range compileStoryExpression(expr) {
			node.blocked = true
			problem["path"] = node.derivePath
			c.issues = append(c.issues, problem)
		}
		if !node.blocked {
			node.dependencies = stateDependencies(expr, nil)
		}
	}
	if hasProps {
		fields, ok := props.(storyObject)
		if !ok {
			invalid("properties", "properties must be an object.")
		} else {
			node.props = make(map[string]*stateSchema)
			node.keys = storyKeys(fields)
			for _, key := range node.keys {
				node.props[key] = c.child(fields[key], stateChild(path+"/properties", key), depth+1, node)
				if c.limit != nil {
					return nil
				}
			}
		}
	}
	if hasItems {
		node.items = c.child(items, path+"/items", depth+1, node)
	}
	return node
}

func stateDisplayHint(value any) bool {
	switch value {
	case "bar", "number", "tags", "inventory", "list", "line":
		return true
	}
	return false
}

func stateNames(value any, allowed ...string) ([]string, bool) {
	list, ok := value.([]any)
	if !ok {
		return nil, false
	}
	names := make([]string, len(list))
	for i, v := range list {
		name, ok := v.(string)
		if !ok || len(allowed) > 0 && !slices.Contains(allowed, name) {
			return nil, false
		}
		names[i] = name
	}
	return names, true
}

func stateDistinct(names []string) bool {
	seen := make(map[string]bool)
	for _, name := range names {
		if seen[name] {
			return false
		}
		seen[name] = true
	}
	return true
}
