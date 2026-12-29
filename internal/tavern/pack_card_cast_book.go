package tavern

import (
	"math"
	"strings"
)

func portableCastFields(value any, allow func(string, any) bool) bool {
	fields, ok := value.(storyObject)
	if !ok {
		return false
	}
	for key, v := range fields {
		if !allow(key, v) {
			return false
		}
	}
	return true
}

// The member becomes a standalone character on adoption. A nonempty world
// can bind a local book by name. Never carry that link or helper code.
func castExtension(key string, v any) bool {
	switch key {
	case "talkativeness":
		text, _ := v.(string)
		n := worldNumber(v)
		return (storyNumber(v) || strings.TrimSpace(text) != "") && !math.IsNaN(n) && !math.IsInf(n, 0)
	case "fav":
		_, ok := v.(bool)
		return ok
	case "depth_prompt":
		return portableCastFields(v, castDepthField)
	case "world":
		return v == ""
	case "regex_scripts":
		rules, ok := v.([]any)
		return ok && len(rules) == 0
	}
	return false
}

func castDepthField(key string, v any) bool {
	switch key {
	case "prompt":
		var f packFindings
		f.text(v)
		_, ok := v.(string)
		return ok && len(f.issues) == 0
	case "depth":
		// Match Dart's in-chat injection bounds without silently rounding.
		n := worldNumber(v)
		return storyNumber(v) && n >= 0 && n <= 10000 && math.Trunc(n) == n
	case "role":
		return v == "system" || v == "user" || v == "assistant" || stateEqual(v, 0) || stateEqual(v, 1) || stateEqual(v, 2)
	}
	return false
}

// The actual list is exported untouched. Parsing must not normalize the
// member or mix its IDs into the host's book.
func portableCastBook(value any) bool {
	book, _ := value.(storyObject)
	rows, ok := book["entries"].([]any)
	if !ok || !portableCastFields(book, castBookField) {
		return false
	}
	parsed, err := parseBook(encoded(book))
	if err != nil || len(parsed.Entries) != len(rows) {
		return false
	}
	var findings packFindings
	for _, v := range rows {
		if !portableCastFields(v, castEntryField) {
			return false
		}
		findings.entry(v.(storyObject), "", true)
	}
	for _, issue := range findings.issues {
		if issue.(storyObject)["code"] != "wi-entry-priority-ignored" {
			return false
		}
	}
	for _, check := range findings.checks {
		if check.(storyObject)["status"] != "compatible" {
			return false
		}
	}
	return true
}

func castBookField(key string, v any) bool {
	switch key {
	case "entries":
		return true
	case "name", "description":
		_, ok := v.(string)
		return ok
	case "scan_depth", "token_budget":
		return storyNumber(v)
	case "recursive_scanning":
		_, ok := v.(bool)
		return ok
	case "extensions":
		ext, ok := v.(storyObject)
		return ok && len(ext) == 0
	}
	return false
}

func castEntryField(key string, v any) bool {
	switch key {
	case "keys", "secondary_keys", "insertion_order", "enabled", "constant", "selective", "content", "priority":
		// parseBook and the standard V3 inspection check these values.
		return true
	case "name", "comment", "id":
		_, ok := v.(string)
		return ok || key == "id" && storyNumber(v)
	case "case_sensitive", "use_regex":
		_, ok := v.(bool)
		return ok
	case "position":
		return v == "before_char" || v == "after_char"
	case "extensions":
		return portableCastFields(v, castEntrySetting)
	}
	return false
}

func castEntrySetting(key string, v any) bool {
	// Only triggers accepts an array. Scalar timer settings must never carry
	// an arbitrary nested payload.
	switch v.(type) {
	case storyObject:
		return false
	case []any:
		return key == "triggers"
	}
	for _, name := range exportWorldFields {
		if name == key {
			return true
		}
	}
	return false
}
