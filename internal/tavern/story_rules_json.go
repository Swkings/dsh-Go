package tavern

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

func storyCopy(raw any) any {
	switch v := raw.(type) {
	case storyObject:
		out := make(storyObject, len(v))
		for key, item := range v {
			out[key] = storyCopy(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = storyCopy(item)
		}
		return out
	}
	return raw
}

func storyNumber(value any) bool {
	switch n := value.(type) {
	case int, int64:
		return true
	case float64:
		return !math.IsNaN(n) && !math.IsInf(n, 0)
	case json.Number:
		f, err := n.Float64()
		return err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return false
}

func storyFinite(raw any) bool {
	switch v := raw.(type) {
	case nil, bool, string:
		return true
	case storyObject:
		for _, item := range v {
			if !storyFinite(item) {
				return false
			}
		}
	case []any:
		for _, item := range v {
			if !storyFinite(item) {
				return false
			}
		}
	default:
		return storyNumber(raw)
	}
	return true
}

func storyVersionOne(raw any) bool {
	if n, ok := raw.(json.Number); ok {
		f, err := n.Float64()
		return err == nil && f == 1
	}
	return raw == 1 || raw == int64(1) || raw == float64(1)
}

// Turn counts must never pass through a lossy int conversion.
func storyInt(value any) (int64, bool) {
	switch n := value.(type) {
	case int:
		return int64(n), n >= 0
	case int64:
		return n, n >= 0
	case float64:
		if n >= 0 && n < 0x1p63 && n == math.Trunc(n) {
			return int64(n), true
		}
	case json.Number:
		i, err := n.Int64()
		return i, err == nil && i >= 0
	}
	return 0, false
}

// Dart String.compareTo orders UTF-16 units, unlike encoding/json's UTF-8
// key order. This difference matters for saved branch fingerprints.
func storyKeys(obj storyObject) []string {
	keys := slices.Collect(maps.Keys(obj))
	slices.SortFunc(keys, func(a, b string) int {
		return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
	})
	return keys
}

func storyFingerprint(raw, version any, finite bool) string {
	if !finite {
		raw = "non-json-story"
	}
	if !storyFinite(version) {
		version = "non-json-version"
	}
	var out strings.Builder
	writeStoryCanonical(&out, storyObject{"story": raw, "version": version})
	return fmt.Sprintf("%x", sha256.Sum256([]byte(out.String())))
}

func writeStoryCanonical(out *strings.Builder, v any) {
	if n, ok := v.(json.Number); ok {
		if i, err := n.Int64(); err == nil {
			v = i
		} else {
			v, _ = n.Float64()
		}
	}
	switch x := v.(type) {
	case storyObject:
		out.WriteByte('{')
		for i, key := range storyKeys(x) {
			if i > 0 {
				out.WriteByte(',')
			}
			writeStoryCanonical(out, key)
			out.WriteByte(':')
			writeStoryCanonical(out, x[key])
		}
		out.WriteByte('}')
	case []any:
		out.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				out.WriteByte(',')
			}
			writeStoryCanonical(out, item)
		}
		out.WriteByte(']')
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 0x1p53 {
			out.WriteString(strconv.FormatInt(int64(x), 10))
		} else {
			out.Write(encoded(x))
			if x == math.Trunc(x) && math.Abs(x) < 1e21 {
				out.WriteString(".0")
			}
		}
	default:
		s, _ := directJSON(x)
		out.WriteString(s)
	}
}
