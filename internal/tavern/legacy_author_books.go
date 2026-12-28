package tavern

import (
	"encoding/json"
	"regexp"
	"strings"
)

var authorBookName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func validAuthorBook(doc storyObject, format string) bool {
	_, entries := doc["entries"]
	switch format {
	case "st-json":
		return entries
	case "dshgo-lorebook":
		_, book := doc["book"].(storyObject)
		_, name := doc["stWorldName"].(string)
		return !entries && doc["format"] == format && storyVersionOne(doc["version"]) && book && (name || doc["stWorldName"] == nil)
	}
	return false
}

func authorBookCandidate(source storyObject, candidate json.RawMessage, saveAs bool) []byte {
	doc, _ := storyJSON(candidate).(storyObject)
	if saveAs {
		if stateEqual(doc, source["base"]) {
			candidate = []byte(source["rawText"].(string))
		}
		if _, err := parseAuthorBook(candidate); err != nil {
			return nil
		}
		return candidate
	}
	format := source["sourceFormat"].(string)
	if !validAuthorBook(doc, format) {
		return nil
	}
	// Dart preserves unchanged originals verbatim. Wrapped books instead
	// export the /book value, never local metadata or authority records.
	if format == "st-json" && stateEqual(doc, source["base"]) {
		candidate = []byte(source["rawText"].(string))
	}
	raw, _, err := draftPackBook(candidate)
	if err != nil {
		return nil
	}
	return raw
}

// The stored base and edit values are Dart jsonEncode output. Preserve their
// object insertion order and exact numbers, including inside edited entries.
// nil removes an object key; a JSON null is an ordinary replacement value.
func authorJSONChange(raw json.RawMessage, path []string, value json.RawMessage) json.RawMessage {
	if len(path) == 0 {
		return value
	}
	if len(raw) == 0 {
		return nil
	}
	var out strings.Builder
	key := path[0]
	switch raw[0] {
	case '{':
		obj := orderedFields(raw)
		if len(path) == 1 && value == nil {
			if obj.values[key] == nil {
				return nil
			}
			delete(obj.values, key)
		} else {
			next := authorJSONChange(obj.values[key], path[1:], value)
			if next == nil {
				return nil
			}
			obj.set(key, next)
		}
		out.WriteByte('{')
		for _, k := range obj.keys {
			if v := obj.values[k]; v != nil {
				if out.Len() > 1 {
					out.WriteByte(',')
				}
				writeWorldJSON(&out, encoded(k))
				out.WriteByte(':')
				out.Write(v)
			}
		}
		out.WriteByte('}')
	case '[':
		var list []json.RawMessage
		json.Unmarshal(raw, &list)
		i := stateIndex(key)
		if i < 0 || i >= len(list) {
			return nil
		}
		list[i] = authorJSONChange(list[i], path[1:], value)
		if list[i] == nil {
			return nil
		}
		out.WriteByte('[')
		for j, v := range list {
			if j != 0 {
				out.WriteByte(',')
			}
			out.Write(v)
		}
		out.WriteByte(']')
	default:
		return nil
	}
	return []byte(out.String())
}
