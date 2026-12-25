package tavern

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
)

type macroVars map[string]any

// Very large decimal exponents produce Infinity in JS. JSON.stringify
// stores non-finite numeric results as null, never an invalid JSON token.
func variableNumber(value any) float64 {
	n := worldNumber(value)
	if s, ok := value.(string); ok && math.IsNaN(n) {
		if huge, err := strconv.ParseFloat(trimWorldSpace(s), 64); err != nil && math.IsInf(huge, 0) {
			return huge
		}
	}
	return n
}

func (v macroVars) MarshalJSON() ([]byte, error) {
	out := make(map[string]any, len(v))
	for key, value := range v {
		if n, ok := value.(float64); ok && math.IsInf(n, 0) {
			value = nil
		}
		out[key] = value
	}
	return json.Marshal(out)
}

// ST distinguishes a missing variable from one explicitly set to null.
// Strings which look numeric are normalized only when reading.
func variableValue(value any) string {
	if v, ok := value.(string); ok && trimWorldSpace(v) == "" {
		return v
	}
	if n := variableNumber(value); !math.IsNaN(n) {
		if math.IsInf(n, 1) {
			return "Infinity"
		}
		if math.IsInf(n, -1) {
			return "-Infinity"
		}
		return worldString(n)
	}
	switch value.(type) {
	case map[string]any, []any:
		return variableJSON(value)
	}
	return worldString(value)
}

func variableJSON(value any) string {
	var out strings.Builder
	writeWorldJSON(&out, encoded(value))
	return out.String()
}

func (v macroVars) get(key string) string {
	if x, ok := v[key]; ok {
		return variableValue(x)
	}
	return ""
}

func (v macroVars) add(key string, amount any) string {
	current := v.get(key)
	var list []any
	if strings.HasPrefix(trimWorldSpace(current), "[") && json.Unmarshal([]byte(current), &list) == nil && list != nil {
		if n, ok := amount.(float64); ok && math.IsInf(n, 0) {
			amount = nil
		}
		result := variableJSON(append(list, amount))
		v[key] = result
		return result
	}
	a, b := variableNumber(current), variableNumber(amount)
	if math.IsNaN(a) || math.IsNaN(b) {
		if current == "0" {
			current = ""
		}
		tail := worldString(amount)
		if n, ok := amount.(float64); ok && math.IsInf(n, 0) {
			tail = variableValue(n)
		}
		next := current + tail
		v[key] = next
		return next
	}
	sum := a + b
	if math.IsNaN(sum) {
		return ""
	}
	v[key] = sum
	return variableValue(sum)
}

func variableKey(key string) (string, float64) {
	n := variableNumber(key)
	if !math.IsNaN(n) {
		key = variableValue(n)
	}
	return key, n
}

func (v macroVars) getKey(name, key string) string {
	raw := worldString(v[name])
	var parsed any
	if json.Unmarshal([]byte(raw), &parsed) != nil || v[name] == nil {
		return v.get(name)
	}
	key, n := variableKey(key)
	index := n >= 0 && n == math.Trunc(n)
	var value any
	switch data := parsed.(type) {
	case map[string]any:
		var ok bool
		value, ok = data[key]
		if !ok {
			return ""
		}
	case []any:
		if key == "length" {
			return strconv.Itoa(len(data))
		}
		if !index || n >= float64(len(data)) {
			return ""
		}
		value = data[int(n)]
	case string:
		units := utf16.Encode([]rune(data))
		if key == "length" {
			return strconv.Itoa(len(units))
		}
		if !index || n >= float64(len(units)) {
			return ""
		}
		value = string(rune(units[int(n)]))
	case nil:
		return "0"
	default:
		return ""
	}
	switch value.(type) {
	case nil, map[string]any, []any:
		return variableJSON(value)
	}
	return variableValue(value)
}

func (v macroVars) setKey(name, key, value string, limit int) {
	raw := trimWorldSpace(worldString(v[name]))
	key, n := variableKey(key)
	if raw == "null" {
		raw = "[]"
		if math.IsNaN(n) {
			raw = "{}"
		}
	}
	if !json.Valid([]byte(raw)) {
		return
	}
	switch raw[0] {
	case '{':
		obj := worldFields([]byte(raw))
		if key != "__proto__" || obj.values[key] != nil {
			obj.set(key, encoded(value))
			orderWorldKeys(obj.keys)
		}
		var out strings.Builder
		obj.write(&out)
		v[name] = out.String()
	case '[':
		var list []any
		if json.Unmarshal([]byte(raw), &list) != nil {
			return
		}
		length := float64(len(list))
		if key == "length" {
			length = variableNumber(value)
		} else if n >= 0 && n == math.Trunc(n) && n < 4294967295 {
			length = max(length, n+1)
		} else {
			return
		}
		// A sparse, user-supplied index can request billions of nulls.
		// Bound the serialized expansion before allocating its holes.
		if !(length >= 0 && length == math.Trunc(length) && length <= float64(len(list)+limit/5)) {
			return
		}
		if size := int(length); size > len(list) {
			list = append(list, make([]any, size-len(list))...)
		} else {
			list = list[:size]
		}
		if key != "length" {
			list[int(n)] = value
		}
		v[name] = variableJSON(list)
	}
}

func variableArity(name string) int {
	switch name {
	case "setvar", "addvar", "getvarkey", "getvarindex", "setglobalvar", "addglobalvar", "getglobalvarkey", "getglobalvarindex":
		return 2
	case "setvarkey", "setvarindex", "setglobalvarkey", "setglobalvarindex":
		return 3
	case "getvar", "incvar", "decvar", "hasvar", "varexists", "deletevar", "flushvar",
		"getglobalvar", "incglobalvar", "decglobalvar", "hasglobalvar", "globalvarexists", "deleteglobalvar", "flushglobalvar":
		return 1
	}
	return 0
}

func (m *macroEval) variables(global bool) macroVars {
	if global {
		return m.global
	}
	return m.local
}

func (m *macroEval) variable(name string, args []string) (string, bool) {
	v := m.variables(strings.Contains(name, "global"))
	name = strings.Replace(name, "global", "", 1)
	key := args[0]
	switch name {
	case "getvar":
		return v.get(key), true
	case "hasvar", "varexists":
		_, ok := v[key]
		return strconv.FormatBool(ok), true
	case "deletevar", "flushvar":
		delete(v, key)
		return "", true
	case "getvarkey", "getvarindex":
		return v.getKey(key, args[1]), true
	}
	if key == "" {
		return "", false
	}
	switch name {
	case "setvar":
		v[key] = args[1]
	case "addvar":
		v.add(key, args[1])
	case "incvar":
		return v.add(key, float64(1)), true
	case "decvar":
		return v.add(key, float64(-1)), true
	case "setvarkey", "setvarindex":
		v.setKey(key, args[1], args[2], m.limit)
	}
	return "", true
}

func macroFalse(text string) bool {
	switch strings.ToLower(trimWorldSpace(text)) {
	case "false", "off", "0":
		return true
	}
	return text == ""
}

func (m *macroEval) expression(c macroCall, depth, offset int) string {
	v := m.variables(c.scope == '$')
	key, op := c.name, c.operator
	current := v.get(key)
	switch op {
	case "":
		return current
	case "++":
		return v.add(key, float64(1))
	case "--":
		return v.add(key, float64(-1))
	case "??", "??=":
		if _, ok := v[key]; ok {
			return current
		}
	case "||", "||=":
		if !macroFalse(current) {
			return current
		}
	}
	value := trimWorldSpace(m.render(c.args[0], depth, offset))
	switch op {
	case "=":
		v[key] = value
	case "||=", "??=":
		v[key] = value
		return value
	case "||", "??":
		return value
	case "+=":
		v.add(key, value)
	case "-=":
		if n := variableNumber(value); !math.IsNaN(n) {
			v.add(key, -n)
		}
	case "==":
		return strconv.FormatBool(current == value)
	case "!=":
		return strconv.FormatBool(current != value)
	case ">":
		return strconv.FormatBool(variableNumber(current) > variableNumber(value))
	case ">=":
		return strconv.FormatBool(variableNumber(current) >= variableNumber(value))
	case "<":
		return strconv.FormatBool(variableNumber(current) < variableNumber(value))
	case "<=":
		return strconv.FormatBool(variableNumber(current) <= variableNumber(value))
	}
	return ""
}
