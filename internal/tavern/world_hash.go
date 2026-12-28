package tavern

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf16"
)

// ST hashes the loader object before the extended V3 decorator parser runs.
// Keep raw values and key order. A Go map round trip would invalidate imported timers.
type worldObject struct {
	keys   []string
	values fields
}

func (o *worldObject) set(key string, value json.RawMessage) {
	if o.values == nil {
		o.values = fields{}
	}
	if _, ok := o.values[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.values[key] = value
}

// Only used on object values of an already decoded JSON document.
func worldFields(raw json.RawMessage) worldObject {
	obj := orderedFields(raw)
	orderWorldKeys(obj.keys)
	return obj
}

func orderedFields(raw json.RawMessage) worldObject {
	var obj worldObject
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.Token()
	for dec.More() {
		key, _ := dec.Token()
		var value json.RawMessage
		dec.Decode(&value)
		obj.set(key.(string), value)
	}
	return obj
}

func worldID(raw json.RawMessage) string {
	if raw == nil {
		return "undefined"
	}
	var v any
	json.Unmarshal(raw, &v)
	return worldString(v)
}

func worldString(v any) string {
	switch x := v.(type) {
	case float64:
		if x == 0 {
			return "0"
		}
	case string:
		return x
	case []any:
		list := make([]string, len(x))
		for i, value := range x {
			if value != nil {
				list[i] = worldString(value)
			}
		}
		return strings.Join(list, ",")
	case map[string]any:
		return "[object Object]"
	}
	return string(encoded(v))
}

func writeWorldJSON(out *strings.Builder, value json.RawMessage) {
	switch value[0] {
	case '{':
		worldFields(value).write(out)
	case '[':
		var list []json.RawMessage
		json.Unmarshal(value, &list)
		out.WriteByte('[')
		for i, v := range list {
			if i != 0 {
				out.WriteByte(',')
			}
			writeWorldJSON(out, v)
		}
		out.WriteByte(']')
	case '"':
		// JSON.stringify leaves U+2028/2029 and HTML characters intact.
		// Preserve lone surrogate escapes that encoding/json would replace.
		for i := 0; i < len(value); i++ {
			if value[i] != '\\' {
				out.WriteByte(value[i])
				continue
			}
			i++
			switch value[i] {
			case '/':
				out.WriteByte('/')
			case 'u':
				unit, _ := strconv.ParseUint(string(value[i+1:i+5]), 16, 16)
				i += 4
				c := rune(unit)
				if utf16.IsSurrogate(c) {
					if i+6 < len(value) && value[i+1] == '\\' && value[i+2] == 'u' {
						low, _ := strconv.ParseUint(string(value[i+3:i+7]), 16, 16)
						if r := utf16.DecodeRune(c, rune(low)); r != '\uFFFD' {
							out.WriteRune(r)
							i += 6
							continue
						}
					}
					out.WriteString("\\u" + strconv.FormatUint(unit, 16))
				} else if c < 32 || c == '"' || c == '\\' {
					quoted := encoded(string(c))
					out.Write(quoted[1 : len(quoted)-1])
				} else {
					out.WriteRune(c)
				}
			default:
				out.WriteByte('\\')
				out.WriteByte(value[i])
			}
		}
	default:
		out.WriteString(worldID(value))
	}
}

func (o worldObject) write(out *strings.Builder) {
	out.WriteByte('{')
	for i, k := range o.keys {
		if i != 0 {
			out.WriteByte(',')
		}
		writeWorldJSON(out, encoded(k))
		out.WriteByte(':')
		writeWorldJSON(out, o.values[k])
	}
	out.WriteByte('}')
}

func (e *worldEntry) hash(world string) int64 {
	var mapped worldObject
	if uid := e.raw.values["uid"]; uid != nil {
		mapped.set("uid", uid)
	}
	mapped.set("world", encoded(world))
	for _, key := range e.raw.keys {
		mapped.set(key, e.raw.values[key])
	}
	decorators := []string{}
	rest := e.Content
	if strings.HasPrefix(rest, "@@") {
		fallback := false
		for i, line := range strings.Split(rest, "\n") {
			if !strings.HasPrefix(line, "@@") {
				rest = strings.SplitN(rest, "\n", i+1)[i]
				break
			}
			if strings.HasPrefix(line, "@@@") {
				if !fallback {
					continue
				}
				line = line[1:]
			}
			fallback = !(strings.HasPrefix(line, "@@activate") || strings.HasPrefix(line, "@@dont_activate"))
			if !fallback {
				decorators = append(decorators, line)
			}
		}
	}
	mapped.set("decorators", encoded(decorators))
	mapped.set("content", encoded(rest))
	orderWorldKeys(mapped.keys)
	var data strings.Builder
	mapped.write(&data)
	return stStringHash(data.String(), 0)
}

// cyrb53 by bryc (public domain/MIT), as used by ST on UTF-16 code units.
func stStringHash(text string, seed int) int64 {
	h1, h2 := uint32(0xdeadbeef)^uint32(seed), uint32(0x41c6ce57)^uint32(seed)
	for _, u := range utf16.Encode([]rune(text)) {
		h1 = (h1 ^ uint32(u)) * 2654435761
		h2 = (h2 ^ uint32(u)) * 1597334677
	}
	h1 = (h1^(h1>>16))*2246822507 ^ (h2^(h2>>13))*3266489909
	h2 = (h2^(h2>>16))*2246822507 ^ (h1^(h1>>13))*3266489909
	return int64(h2&2097151)<<32 | int64(h1)
}
