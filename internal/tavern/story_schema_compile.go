package tavern

import "slices"

type stateSchemaCompiler struct {
	nodes  int
	issues []any
	limit  storyObject
}

func (c *stateSchemaCompiler) compile(value any, path string, depth int) *stateSchema {
	c.nodes++
	if c.nodes > 2048 || depth > 64 {
		c.limit = storyIssue("schema_limit", path, "Schema exceeds 2048 nodes or depth 64.")
		return nil
	}
	raw, ok := value.(storyObject)
	if !ok {
		c.issues = append(c.issues, storyIssue("schema_shape", path, "A schema node must be an object."))
		return &stateSchema{blocked: true}
	}
	node := &stateSchema{}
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
		if _, ok := stateNames(by, "model", "rules", "user"); !ok {
			issue("invalid", "schema_permission", "x-dsh-by", "Permissions must be an array of actor names.")
		}
	}
	if hidden, present := raw["x-dsh-hidden"]; present {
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
	if show, present := raw["x-dsh-show"]; present {
		switch show {
		case "bar", "number", "tags", "inventory", "list", "line":
		default:
			issue("unknown", "schema_show", "x-dsh-show", "Unknown display hint is preserved for the UI.")
		}
	}
	if expr, present := raw["x-dsh-derive"]; present {
		for _, problem := range compileStoryExpression(expr) {
			node.blocked = true
			problem["path"] = path + "/x-dsh-derive"
			c.issues = append(c.issues, problem)
		}
	}
	if hasProps {
		fields, ok := props.(storyObject)
		if !ok {
			invalid("properties", "properties must be an object.")
		} else {
			node.props = make(map[string]*stateSchema)
			for _, key := range storyKeys(fields) {
				node.props[key] = c.compile(fields[key], stateChild(path+"/properties", key), depth+1)
				if c.limit != nil {
					return nil
				}
			}
		}
	}
	if hasItems {
		node.items = c.compile(items, path+"/items", depth+1)
	}
	return node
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
