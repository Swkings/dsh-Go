package tavern

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"unicode/utf8"
)

// Dart's UTF-8 decoder consumes one BOM. Its lorebook object reader then
// consumes a second one. Keep the original bytes for digest and export.
func packResourceJSON(raw []byte, kind string) []byte {
	raw = bytes.TrimPrefix(raw, []byte("\uFEFF"))
	if kind == "lorebook" {
		raw = bytes.TrimPrefix(raw, []byte("\uFEFF"))
	}
	return raw
}

// Admission parses declared documents only. Unknown assets and unlisted
// members stay in the original archive, unreachable through resource lookup.
func inspectPack(pack decodedPack) (storyObject, error) {
	rows := []any{}
	for _, resource := range packRows(pack.manifest["resources"]) {
		path := resource["path"].(string)
		kind := resource["kind"].(string)
		row := storyObject{"localId": resource["localId"], "kind": kind, "path": path}
		raw := pack.files[path]
		switch kind {
		case "lorebook", "regex", "castCard":
			var document any
			if !utf8.Valid(raw) || json.Unmarshal(packResourceJSON(raw, kind), &document) != nil {
				return nil, errPackInvalid
			}
			f := packFindings{checks: []any{}}
			if err := f.document(resource, document); err != nil {
				return nil, err
			}
			row["regexDiagnostics"] = f.checks
			if len(f.issues) > 0 {
				row["issues"] = f.issues
			}
		default:
			row["opaque"] = true
		}
		rows = append(rows, row)
	}
	return storyObject{"resources": rows, "dshgo": storyObject{"issues": packDefinitionIssues(pack.manifest)}}, nil
}

// The Dart catalog preserves fields that may have no live Go representation.
// Validate the V3 envelope here and leave shelf validation to ImportPackCast.
func (f *packFindings) document(resource storyObject, value any) error {
	obj, _ := value.(storyObject)
	switch resource["kind"] {
	case "castCard":
		if _, ok := obj["spec_version"].(string); obj["spec"] != "chara_card_v3" || !ok {
			return errPackInvalid
		}
		data, _ := obj["data"].(storyObject)
		if _, ok := data["name"].(string); !ok {
			return errPackInvalid
		}
		f.card(data)
	case "lorebook":
		targets, err := packBookPointers(obj["entries"])
		if err != nil || !mappedPackEntries(resource, targets) {
			return errPackInvalid
		}
		f.book(obj, "$", targets)
	default:
		if obj != nil {
			if len(packRows(resource["entries"])) > 0 && !mappedPackEntries(resource, map[string]bool{"": true}) {
				return errPackInvalid
			}
			f.rule(obj, "$", true)
			return nil
		}
		rules, ok := value.([]any)
		if !ok {
			return errPackInvalid
		}
		targets := map[string]bool{}
		for i, rule := range rules {
			if _, ok := rule.(storyObject); ok {
				targets["/"+strconv.Itoa(i)] = true
			}
		}
		if !mappedPackEntries(resource, targets) {
			return errPackInvalid
		}
		for i, rule := range rules {
			f.rule(rule, fmt.Sprintf("$[%d]", i), true)
		}
		return nil
	}
	for _, check := range f.checks {
		f.regexIssue(check.(storyObject))
	}
	return nil
}

// V3 character books resolve duplicate ids to the last row. Older rows are
// legal mapping targets, but only the surviving entries require a stable id.
func packBookPointers(value any) (map[string]bool, error) {
	targets := map[string]bool{}
	switch entries := value.(type) {
	case storyObject:
		for key, raw := range entries {
			if _, ok := raw.(storyObject); !ok {
				return nil, errPackInvalid
			}
			targets[stateChild("/entries", key)] = true
		}
	case []any:
		latest := map[string]string{}
		for i, raw := range entries {
			row, ok := raw.(storyObject)
			if !ok {
				return nil, errPackInvalid
			}
			id := strconv.Itoa(i)
			if row["id"] != nil {
				id = worldString(row["id"])
			}
			pointer := "/entries/" + strconv.Itoa(i)
			targets[pointer] = false
			latest[id] = pointer
		}
		for _, pointer := range latest {
			targets[pointer] = true
		}
	default:
		return nil, errPackInvalid
	}
	return targets, nil
}

func mappedPackEntries(resource storyObject, targets map[string]bool) bool {
	mapped := map[string]bool{}
	for _, row := range packRows(resource["entries"]) {
		ptr := row["pointer"].(string)
		if _, ok := targets[ptr]; !ok {
			return false
		}
		mapped[ptr] = true
	}
	for ptr, required := range targets {
		if required && !mapped[ptr] {
			return false
		}
	}
	return true
}

func inspectPackRegex(value any, path string) storyObject {
	rule := regexRows([]any{value})
	code, status := "compiled", "compatible"
	switch {
	case len(rule) == 0:
		code, status = "invalid-rule", "incompatible"
	case rule[0].Invalid:
		code, status = "invalid-script", "incompatible"
	default:
		path += ".findRegex"
		if rule[0].Substitute != 0 {
			code, status = "runtime-check", "deferred"
		} else if len(rule[0].Pattern) > regexInput {
			code, status = "pattern-limit", "skipped"
		} else if rule[0].Pattern == "" {
			code, status = "invalid-pattern", "incompatible"
		} else if re, _ := compileRegex(rule[0].Pattern); re == nil {
			code, status = "incompatible-pattern", "incompatible"
		}
	}
	return storyObject{"code": code, "status": status, "path": path}
}
