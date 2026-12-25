package tavern

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Mirrors packages/dsh_tavern/lib/src/state/json_logic.dart and its pinned
// json-logic-js 2.0.5 semantics (see state/JSONLOGIC-LICENSE.txt).
func compileStoryExpression(expr any) []map[string]any {
	l := storyLogic{issues: []map[string]any{}}
	// Limits and JSON validation precede the static operator walk. Only
	// evaluation may skip an unselected if/and/or branch.
	l.count(expr, 0)
	l.compile(expr)
	return l.issues
}

func evaluateStoryExpression(expr, state any) (any, []map[string]any) {
	l := storyLogic{issues: compileStoryExpression(expr)}
	l.data = l.document(state, true)
	value := l.document(l.eval(expr), false)
	if len(l.issues) != 0 {
		return nil, l.issues
	}
	return value, l.issues
}

type storyLogic struct {
	nodes  int
	data   any
	issues []map[string]any
}

func (l *storyLogic) fail(code, message string) {
	if len(l.issues) == 0 {
		l.issues = append(l.issues, map[string]any{"code": code, "path": "", "message": message, "kind": "invalid"})
	}
}

// A copied state is one private JS document. Repeated var lookups share the
// same reference, even for empty arrays. Literal arrays always get a new one.
type logicRef struct{ value any }
type logicUndefined struct{}

// JS string indexing may return half of a surrogate pair. Keep the unit
// distinct through comparisons and JSON encoding instead of merging both
// halves into the same Unicode replacement character.
type logicSurrogate uint16

func (u logicSurrogate) MarshalJSON() ([]byte, error) {
	return fmt.Appendf(nil, `"\u%04x"`, u), nil
}

func logicUnbox(v any) any {
	if ref, ok := v.(*logicRef); ok {
		return ref.value
	}
	return v
}

func logicScalar(v any) bool {
	switch v.(type) {
	case nil, bool, string, logicSurrogate:
		return true
	}
	n, ok := logicNumeric(v)
	return ok && !math.IsNaN(n) && !math.IsInf(n, 0)
}

func (l *storyLogic) count(v any, depth int) {
	l.nodes++
	if l.nodes > 4096 || depth > 64 {
		l.fail("logic_limit", "Expression exceeds 4096 nodes or depth 64.")
		return
	}
	switch value := v.(type) {
	case map[string]any:
		for _, item := range value {
			l.count(item, depth+1)
			if len(l.issues) != 0 {
				return
			}
		}
	case []any:
		for _, item := range value {
			l.count(item, depth+1)
			if len(l.issues) != 0 {
				return
			}
		}
	default:
		if !logicScalar(value) {
			l.fail("logic_json", "Expression must be finite JSON.")
		}
	}
}

// Box containers on the way in and detach the returned JSON on the way out.
func (l *storyLogic) document(v any, input bool) any {
	if len(l.issues) != 0 {
		return nil
	}
	var result any
	switch value := logicUnbox(v).(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for k, child := range value {
			out[k] = l.document(child, input)
		}
		result = out
	case []any:
		out := make([]any, len(value))
		for i, child := range value {
			out[i] = l.document(child, input)
		}
		result = out
	default:
		if !logicScalar(value) {
			if input {
				l.fail("logic_data", "Data must be finite JSON.")
			} else {
				l.fail("logic_result", "JsonLogic returned undefined, a non-JSON value or a non-finite number.")
			}
		}
		return value
	}
	if input {
		return &logicRef{result}
	}
	return result
}

func logicCall(expr map[string]any) (string, []any) {
	for op, raw := range expr {
		if args, ok := raw.([]any); ok {
			return op, args
		}
		return op, []any{raw}
	}
	return "", nil
}

func (l *storyLogic) compile(expr any) {
	if len(l.issues) != 0 {
		return
	}
	switch x := expr.(type) {
	case []any:
		for _, child := range x {
			l.compile(child)
		}
	case map[string]any:
		if len(x) != 1 {
			return
		}
		op, args := logicCall(x)
		switch op {
		case "var":
			key := logicAt(args, 0)
			_, text := key.(string)
			if _, num := logicNumeric(key); !text && !num {
				l.fail("logic_dynamic_var", "var requires a static string or finite numeric path.")
				return
			}
			args = args[1:]
		case "if", "and", "or", "!", "!!", "==", "===", "!=", "!==", ">", "<", ">=", "<=", "+", "-", "*", "/", "%", "min", "max":
		default:
			l.fail("logic_operator", "Unsupported JsonLogic operator: "+op+".")
			return
		}
		l.compile(args)
	}
}

func logicAt(values []any, index int) any {
	if index >= len(values) {
		return logicUndefined{}
	}
	return values[index]
}

func (l *storyLogic) eval(expr any) any {
	if len(l.issues) != 0 {
		return nil
	}
	if a, ok := expr.([]any); ok {
		return &logicRef{l.values(a)}
	}
	m, ok := expr.(map[string]any)
	if !ok {
		return expr
	}
	if len(m) != 1 {
		return &logicRef{m}
	}
	op, args := logicCall(m)
	switch op {
	case "if":
		for len(args) >= 2 {
			if storyTruthy(l.eval(args[0])) {
				return l.eval(args[1])
			}
			args = args[2:]
		}
		if len(args) == 1 {
			return l.eval(args[0])
		}
		return nil
	case "and", "or":
		var result any = logicUndefined{}
		for _, arg := range args {
			result = l.eval(arg)
			if storyTruthy(result) == (op == "or") {
				break
			}
		}
		return result
	}
	values := l.values(args)
	a, b := logicAt(values, 0), logicAt(values, 1)
	switch op {
	case "var":
		return logicLookup(l.data, l.text(a), b)
	case "!":
		return !storyTruthy(a)
	case "!!":
		return storyTruthy(a)
	case "===", "!==":
		return logicStrict(a, b) == (op == "===")
	case "==", "!=":
		return l.equal(a, b) == (op == "==")
	case ">", ">=":
		return l.relation(a, b, op)
	case "<", "<=":
		c := logicAt(values, 2)
		return l.relation(a, b, op) && (c == logicUndefined{} || l.relation(b, c, op))
	default:
		return l.arithmetic(op, values, a, b)
	}
}

func (l *storyLogic) values(args []any) []any {
	out := make([]any, len(args))
	for i, a := range args {
		out[i] = l.eval(a)
	}
	return out
}

func logicLookup(data any, path string, fallback any) any {
	if path == "" {
		return data
	}
	if fallback == (logicUndefined{}) {
		fallback = nil
	}
	for _, token := range strings.Split(path, ".") {
		switch value := logicUnbox(data).(type) {
		case map[string]any:
			var ok bool
			data, ok = value[token]
			if !ok {
				return fallback
			}
		case []any:
			if token == "length" {
				data = len(value)
				continue
			}
			i, err := strconv.Atoi(token)
			if err != nil || i < 0 || i >= len(value) || strconv.Itoa(i) != token {
				return fallback
			}
			data = value[i]
		case string:
			if token == "length" {
				data = utf16Length(value)
				continue
			}
			units := utf16.Encode([]rune(value))
			i, err := strconv.Atoi(token)
			if err != nil || i < 0 || i >= len(units) || strconv.Itoa(i) != token {
				return fallback
			}
			r := rune(units[i])
			if utf16.IsSurrogate(r) {
				data = logicSurrogate(r)
			} else {
				data = string(r)
			}
		case logicSurrogate:
			switch token {
			case "length":
				data = 1
			case "0":
			default:
				return fallback
			}
		default:
			return fallback
		}
	}
	return data
}
