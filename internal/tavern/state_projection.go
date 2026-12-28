package tavern

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Keep the position of hidden or mistyped array items. An object can
// omit members instead, including preserved keys absent from its schema.
func publicState(node *stateSchema, value any) (any, bool) {
	if node == nil || node.hidden || !node.accepts(value, stateNumber(value)) || node.blocked && len(node.types) == 0 && !node.derived {
		return nil, false
	}
	switch v := value.(type) {
	case storyObject:
		out := storyObject{}
		for key, item := range v {
			if visible, ok := publicState(node.props[key], item); ok {
				out[key] = visible
			}
		}
		return out, true
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i], _ = publicState(node.items, item)
		}
		return out, true
	}
	// Dart's jsonEncode distinguishes 1 from 1.0, even inside containers.
	if n, ok := stateNativeInt(value); ok {
		return n, true
	}
	if n, ok := logicNumeric(value); ok {
		text := string(encoded(n))
		if !strings.ContainsAny(text, ".e") {
			text += ".0"
		}
		return json.Number(text), true
	}
	return value, true
}

var statePlaceholder = regexp.MustCompile(`\{\{state(:[^}]*)?\}\}`)

func stateProjection(definition storyObject, value any, exists bool) (summary, role string, depth int, issues []any) {
	var root *stateSchema
	if raw, ok := definition["schema"]; ok {
		var compiler stateSchemaCompiler
		root = compiler.compile(raw, "/schema", 0)
		if compiler.limit != nil {
			issues = append(issues, compiler.limit)
			root = nil
		}
		issues = append(issues, compiler.issues...)
		if root != nil && !root.blocked {
			var session stateSession
			session.compileRules(definition)
			issues = append(issues, session.Issues...)
		}
	}
	_, _, pinIssues := statePaths(root, definition, value, exists)
	issues = append(issues, pinIssues...)
	depth, role = 1, "system"
	if raw, ok := definition["depth"]; ok {
		if n, ok := stateNativeInt(raw); ok && n >= 0 && n <= 10000 {
			depth = int(n)
		} else {
			issues = append(issues, storyIssue("summary_depth", "/depth", "Depth must be an integer in 0..10000; default 1 is used."))
		}
	}
	if raw, ok := definition["role"]; ok {
		switch raw {
		case "system", "user", "assistant":
			role = raw.(string)
		default:
			issues = append(issues, storyIssue("summary_role", "/role", "Role must be system, user or assistant; default system is used."))
		}
	}
	var public any
	var available bool
	if exists && storyFinite(value) {
		public, available = publicState(root, value)
	}
	if available {
		summary, _ = directJSON(public)
	}
	template, provided := definition["summary"]
	if text, ok := template.(string); ok {
		// Read the replacement from the filtered tree only. A null placeholder
		// is visible only when the original value itself passed the schema.
		summary = statePlaceholder.ReplaceAllStringFunc(text, func(token string) string {
			if token == "{{state}}" {
				return summary
			}
			pointer := token[len("{{state:") : len(token)-2]
			path, err := stateTokens(pointer)
			if err != nil {
				issues = append(issues, err)
				return ""
			}
			source, found := stateLookup(value, path)
			target, shown := stateLookup(public, path)
			if available && found && shown {
				node := stateSchemaAt(root, path, value)
				if node != nil && !node.hidden && node.accepts(source, stateNumber(source)) {
					if s, ok := target.(string); ok {
						return s
					}
					result, _ := directJSON(target)
					return result
				}
			}
			issues = append(issues, storyIssue("summary_pointer", pointer, "Summary pointer is missing, unknown or hidden."))
			return ""
		})
	} else {
		if provided {
			issues = append(issues, storyIssue("summary_template", "/summary", "summary must be a string; the public default is used."))
		}
		if available {
			var b strings.Builder
			b.WriteString(summary)
			stateWalk(root, value, true, func(item stateInstance) {
				description, _ := item.node.raw["description"].(string)
				if item.node.hidden || description == "" {
					return
				}
				path := statePointer(item.tokens)
				if path == "" {
					path = "/"
				}
				b.WriteString("\n" + path + ": " + description)
			})
			summary = b.String()
		}
	}
	// A blocked root can still have a public preview. engine_state.dart only
	// injects summaries for executable definitions with a public value.
	if !available || root.blocked {
		summary = ""
	}
	return
}
