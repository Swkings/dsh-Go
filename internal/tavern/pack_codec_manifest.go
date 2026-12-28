package tavern

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"
)

func decodePackManifest(raw []byte, files map[string][]byte) (storyObject, error) {
	text := bytes.TrimPrefix(raw, []byte("\uFEFF"))
	if !utf8.Valid(text) || !json.Valid(text) {
		return nil, errPackInvalid
	}
	manifest, _ := storyJSON(text).(storyObject)
	// formatVersion is an integer token. The two opaque identities, including
	// any leading BOM or whitespace in their string values, stay untouched.
	if manifest["formatVersion"] != json.Number("1") {
		return nil, errPackInvalid
	}
	for _, key := range []string{"packId", "packVersion"} {
		if value, _ := manifest[key].(string); value == "" {
			return nil, errPackInvalid
		}
	}
	for _, key := range []string{"schemaPatches", "resources", "references"} {
		if value, exists := manifest[key]; exists {
			if _, ok := value.([]any); !ok {
				return nil, errPackInvalid
			}
		}
	}
	resources, _ := manifest["resources"].([]any)
	ids := map[string]bool{}
	for _, item := range resources {
		resource, _ := item.(storyObject)
		id, _ := resource["localId"].(string)
		if id == "" || ids[id] {
			return nil, errPackInvalid
		}
		ids[id] = true
		kind, _ := resource["kind"].(string)
		switch kind {
		case "lorebook", "regex", "castCard", "quickReplies", "asset", "opaque":
		default:
			return nil, errPackInvalid
		}
		path, _ := resource["path"].(string)
		if _, ok := files[path]; !ok || !packPath(path) {
			return nil, errPackInvalid
		}
		if entries, exists := resource["entries"]; exists {
			if kind != "lorebook" && kind != "regex" || !validPackEntries(entries) {
				return nil, errPackInvalid
			}
		}
	}
	return manifest, nil
}

// Entry identities and pointers are unique within one resource. Resolving
// the pointers requires the resource's own decoder and belongs to inspection.
func validPackEntries(raw any) bool {
	entries, ok := raw.([]any)
	if !ok {
		return false
	}
	ids, pointers := map[string]bool{}, map[string]bool{}
	for _, item := range entries {
		entry, _ := item.(storyObject)
		id, _ := entry["localId"].(string)
		pointer, ok := entry["pointer"].(string)
		if id == "" || ids[id] || !ok || pointers[pointer] {
			return false
		}
		ids[id], pointers[pointer] = true, true
	}
	return true
}
