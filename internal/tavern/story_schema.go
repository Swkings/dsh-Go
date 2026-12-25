package tavern

import (
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Only validate the value captured for this turn. State defaults, derivations,
// rules and writes do not run while inspecting a story condition.
func validateStoryState(definition, value any, exists bool) []any {
	raw, _ := definition.(storyObject)
	schema, ok := raw["schema"]
	if !ok {
		return nil
	}
	var compiler stateSchemaCompiler
	root := compiler.compile(schema, "/schema", 0)
	if compiler.limit != nil || root.blocked {
		issues := compiler.issues
		if compiler.limit != nil {
			issues = append([]any{compiler.limit}, issues...)
		}
		return append(issues, storyObject{"kind": "director", "code": "story_state_definition_unavailable"})
	}
	if !exists {
		return []any{storyIssue("value_missing", "", "The state value is missing.")}
	}
	if !storyFinite(value) {
		return []any{storyIssue("value_json", "", "Values must be finite JSON.")}
	}
	return root.validate(value, "", nil)
}

type stateSchema struct {
	raw             storyObject
	allowed, keys   []string
	hidden, derived bool
	dependencies    [][]string
	derivePath      string
	blocked         bool
	types, required []string
	closed          bool
	props           map[string]*stateSchema
	items           *stateSchema
	enum            []any
	bounds          map[string]*big.Float
}

var stateEscapes = strings.NewReplacer("~", "~0", "/", "~1")

func stateChild(parent, key string) string { return parent + "/" + stateEscapes.Replace(key) }

func stateEqual(a, b any) bool { return stateSame(a, b, false) }

// Only derivation observes the sign of zero. Receipts and ordinary writes
// continue to compare numeric values independently of that sign.
func stateSame(a, b any, signed bool) bool {
	equal := func(x, y any) bool { return stateSame(x, y, signed) }
	switch x := a.(type) {
	case storyObject:
		y, ok := b.(storyObject)
		return ok && maps.EqualFunc(x, y, equal)
	case []any:
		y, ok := b.([]any)
		return ok && slices.EqualFunc(x, y, equal)
	case nil, bool, string:
		return a == b
	default:
		left, right := stateNumber(a), stateNumber(b)
		return left != nil && right != nil && left.Cmp(right) == 0 && (!signed || left.Signbit() == right.Signbit())
	}
}

func (s *stateSchema) accepts(value any, n *big.Float) bool {
	if len(s.types) == 0 {
		return true
	}
	switch value.(type) {
	case storyObject:
		return slices.Contains(s.types, "object")
	case []any:
		return slices.Contains(s.types, "array")
	case string:
		return slices.Contains(s.types, "string")
	case nil:
		return slices.Contains(s.types, "null")
	case bool:
		return slices.Contains(s.types, "boolean")
	default:
		return n != nil && (slices.Contains(s.types, "number") || n.IsInt() && slices.Contains(s.types, "integer"))
	}
}

func (s *stateSchema) validate(value any, path string, issues []any) []any {
	// Unsupported constraints isolate the affected subtree, not its siblings.
	if s.blocked {
		return issues
	}
	n := stateNumber(value)
	if !s.accepts(value, n) {
		return append(issues, storyIssue("value_type", path, "Value does not match the schema type."))
	}
	add := func(code, message string) { issues = append(issues, storyIssue(code, path, message)) }
	if s.enum != nil && !slices.ContainsFunc(s.enum, func(entry any) bool { return stateEqual(value, entry) }) {
		add("value_enum", "Value is not in enum.")
	}
	if n != nil {
		if min := s.bounds["minimum"]; min != nil && n.Cmp(min) < 0 {
			add("value_minimum", "Value is below minimum.")
		}
		if max := s.bounds["maximum"]; max != nil && n.Cmp(max) > 0 {
			add("value_maximum", "Value is above maximum.")
		}
		if min := s.bounds["exclusiveMinimum"]; min != nil && n.Cmp(min) <= 0 {
			add("value_exclusive_minimum", "Value must exceed exclusiveMinimum.")
		}
		if max := s.bounds["exclusiveMaximum"]; max != nil && n.Cmp(max) >= 0 {
			add("value_exclusive_maximum", "Value must be below exclusiveMaximum.")
		}
	}
	switch v := value.(type) {
	case string:
		length := stateNumber(utf8.RuneCountInString(v))
		if min := s.bounds["minLength"]; min != nil && length.Cmp(min) < 0 {
			add("value_min_length", "String has too few Unicode scalar values.")
		}
		if max := s.bounds["maxLength"]; max != nil && length.Cmp(max) > 0 {
			add("value_max_length", "String has too many Unicode scalar values.")
		}
	case storyObject:
		for _, k := range s.required {
			if _, ok := v[k]; !ok {
				issues = append(issues, storyIssue("value_required", stateChild(path, k), "Required property is missing."))
			}
		}
		for _, k := range storyKeys(v) {
			if child := s.props[k]; child != nil {
				issues = child.validate(v[k], stateChild(path, k), issues)
			} else if s.closed {
				issues = append(issues, storyIssue("value_additional", stateChild(path, k), "Additional property is not permitted."))
			}
		}
	case []any:
		length := stateNumber(len(v))
		if min := s.bounds["minItems"]; min != nil && length.Cmp(min) < 0 {
			add("value_min_items", "Array has too few items.")
		}
		if max := s.bounds["maxItems"]; max != nil && length.Cmp(max) > 0 {
			add("value_max_items", "Array has too many items.")
		}
		if s.items != nil {
			for i, item := range v {
				issues = s.items.validate(item, stateChild(path, strconv.Itoa(i)), issues)
			}
		}
	}
	return issues
}
