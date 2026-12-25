package social

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Use integer values throughout. The Worker cannot round-trip integers
// outside the exact JSON number range of its JavaScript implementation.
func parseObject(data []byte) map[string]any {
	if !utf8.Valid(data) || !json.Valid(data) || !pairedEscapes(data) {
		return nil
	}
	reader := json.NewDecoder(bytes.NewReader(data))
	reader.UseNumber()
	var obj map[string]any
	if reader.Decode(&obj) != nil {
		return nil
	}
	if _, ok := integers(obj); !ok {
		return nil
	}
	return obj
}

// encoding/json silently turns unpaired surrogate escapes into U+FFFD.
// Check complete escapes after json.Valid and before projecting signed text.
func pairedEscapes(data []byte) bool {
	high := false
	for len(data) > 0 {
		i := bytes.IndexByte(data, '\\')
		if i < 0 {
			break
		}
		if high && i != 0 {
			return false
		}
		data = data[i+1:]
		if data[0] != 'u' {
			if high {
				return false
			}
			data = data[1:]
			continue
		}
		n, _ := strconv.ParseUint(string(data[1:5]), 16, 16)
		if (n >= 0xdc00 && n <= 0xdfff) != high {
			return false
		}
		high = n >= 0xd800 && n < 0xdc00
		data = data[5:]
	}
	return !high
}

func integers(value any) (any, bool) {
	switch v := value.(type) {
	case json.Number:
		n, err := v.Int64()
		return n, err == nil && n > -(1<<53) && n < 1<<53
	case map[string]any:
		for k, x := range v {
			y, ok := integers(x)
			if !ok {
				return nil, false
			}
			v[k] = y
		}
	case []any:
		for i, x := range v {
			y, ok := integers(x)
			if !ok {
				return nil, false
			}
			v[i] = y
		}
	}
	return value, true
}

// Cards use Dart / JavaScript UTF-16 ordering, not Go's UTF-8 map ordering.
// In particular supplementary characters sort before private-use BMP keys.
func canonical(value any) string {
	var b strings.Builder
	writeJSON(&b, value)
	return b.String()
}

func writeJSON(b *strings.Builder, value any) {
	switch v := value.(type) {
	case map[string]any:
		keys := slices.SortedFunc(maps.Keys(v), func(a, b string) int {
			return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
		})
		b.WriteByte('{')
		for i, key := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			quoteJSON(b, key)
			b.WriteByte(':')
			writeJSON(b, v[key])
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('[')
		for i, x := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSON(b, x)
		}
		b.WriteByte(']')
	case string:
		quoteJSON(b, v)
	case int64:
		b.WriteString(strconv.FormatInt(v, 10))
	case bool:
		b.WriteString(strconv.FormatBool(v))
	case nil:
		b.WriteString("null")
	}
}

// encoding/json also escapes HTML and the two Unicode line separators;
// those extra escapes change both signatures and the encrypted mail budget.
func quoteJSON(b *strings.Builder, v string) {
	const hex = "0123456789abcdef"
	b.WriteByte('"')
	for _, r := range v {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString("\\n")
		case '\t':
			b.WriteString("\\t")
		case '\r':
			b.WriteString("\\r")
		case '\f':
			b.WriteString("\\f")
		case '\b':
			b.WriteString("\\b")
		default:
			if r < 32 {
				b.WriteString("\\u00")
				b.WriteByte(hex[r>>4])
				b.WriteByte(hex[r&15])
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}
