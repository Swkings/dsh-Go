package tavern

import (
	"encoding/json"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Only expressions use JS Number semantics. Uncomputed literals and state
// keep their original integer precision.
func logicNumeric(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

func storyTruthy(value any) bool {
	switch x := logicUnbox(value).(type) {
	case nil, logicUndefined:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	}
	if n, ok := logicNumeric(value); ok {
		return n != 0 && !math.IsNaN(n)
	}
	return true
}

func (l *storyLogic) text(value any) string {
	switch v := logicUnbox(value).(type) {
	case logicUndefined:
		return "undefined"
	case logicSurrogate:
		return string(rune(v))
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(v)
	case string:
		return v
	case []any:
		parts := make([]string, len(v))
		for i, x := range v {
			if x != nil && x != (logicUndefined{}) {
				parts[i] = l.text(x)
			}
		}
		return strings.Join(parts, ",")
	case map[string]any:
		if _, exists := v["toString"]; exists {
			l.fail("logic_coercion", "A JSON object shadows toString with a non-callable value.")
		}
		return "[object Object]"
	}
	n, _ := logicNumeric(value)
	if math.IsNaN(n) {
		return "NaN"
	}
	if math.IsInf(n, 1) {
		return "Infinity"
	}
	if math.IsInf(n, -1) {
		return "-Infinity"
	}
	return worldString(n)
}

var logicRadix = regexp.MustCompile(`^0(?:[xX][0-9a-fA-F]+|[bB][01]+|[oO][0-7]+)$`)
var logicFloat = regexp.MustCompile(`^[+-]?(?:Infinity|(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][+-]?[0-9]+)?)`)

// + and * consume a parseFloat prefix. Other numeric operators use Number
// on the whole value, including unsigned binary, octal and hex strings.
func (l *storyLogic) number(value any, prefix bool) float64 {
	if n, ok := logicNumeric(value); ok {
		if prefix && n == 0 {
			return 0
		}
		return n
	}
	if !prefix {
		switch v := value.(type) {
		case nil:
			return 0
		case bool:
			if v {
				return 1
			}
			return 0
		}
	}
	s := trimWorldSpace(l.text(value))
	if !prefix {
		if s == "" {
			return 0
		}
		if logicRadix.MatchString(s) {
			n, _ := new(big.Int).SetString(s, 0)
			f, _ := n.Float64()
			return f
		}
	}
	token := logicFloat.FindString(s)
	if token == "" || !prefix && token != s {
		return math.NaN()
	}
	n, _ := strconv.ParseFloat(token, 64)
	return n
}

func logicStrict(a, b any) bool {
	if x, ok := logicNumeric(a); ok {
		y, ok := logicNumeric(b)
		return ok && x == y
	}
	return a == b
}

func (l *storyLogic) primitive(x any) any {
	if _, ok := x.(*logicRef); ok {
		return l.text(x)
	}
	return x
}

func (l *storyLogic) equal(a, b any) bool {
	if logicStrict(a, b) {
		return true
	}
	if a == nil || a == (logicUndefined{}) {
		return b == nil || b == (logicUndefined{})
	}
	if b == nil || b == (logicUndefined{}) {
		return false
	}
	_, left := a.(*logicRef)
	_, right := b.(*logicRef)
	if left && right {
		return false
	}
	a, b = l.primitive(a), l.primitive(b)
	if x, ok := a.(string); ok {
		if y, ok := b.(string); ok {
			return x == y
		}
	}
	return l.number(a, false) == l.number(b, false)
}

func logicUnits(value any) ([]uint16, bool) {
	switch v := value.(type) {
	case string:
		return utf16.Encode([]rune(v)), true
	case logicSurrogate:
		return []uint16{uint16(v)}, true
	}
	return nil, false
}

func (l *storyLogic) relation(a, b any, op string) bool {
	a, b = l.primitive(a), l.primitive(b)
	x, xs := logicUnits(a)
	y, ys := logicUnits(b)
	var left, right float64
	if xs && ys {
		left = float64(slices.Compare(x, y))
	} else {
		left, right = l.number(a, false), l.number(b, false)
	}
	switch op {
	case "<":
		return left < right
	case "<=":
		return left <= right
	case ">":
		return left > right
	default:
		return left >= right
	}
}

func (l *storyLogic) arithmetic(op string, values []any, a, b any) any {
	switch op {
	case "+":
		sum := 0.0
		for _, value := range values {
			sum = l.number(sum, true) + l.number(value, true)
		}
		return sum
	case "*":
		if len(values) == 0 {
			l.fail("logic_arity", "* requires an argument.")
			return nil
		}
		product := values[0]
		for _, value := range values[1:] {
			product = l.number(product, true) * l.number(value, true)
		}
		return product
	case "-":
		if b == (logicUndefined{}) {
			return -l.number(a, false)
		}
		return l.number(a, false) - l.number(b, false)
	case "/":
		return l.number(a, false) / l.number(b, false)
	case "%":
		return math.Mod(l.number(a, false), l.number(b, false))
	default:
		result := math.Inf(1)
		if op == "max" {
			result = math.Inf(-1)
		}
		for _, value := range values {
			// Conversion can fail even after an earlier NaN.
			n := l.number(value, false)
			if op == "min" {
				result = min(result, n)
			} else {
				result = max(result, n)
			}
		}
		return result
	}
}
