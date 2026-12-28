package tavern

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"unicode/utf8"
)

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
			if !utf8.Valid(raw) || json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), &document) != nil {
				return nil, errPackInvalid
			}
			issues, err := inspectPackDocument(resource, document, raw)
			if err != nil {
				return nil, err
			}
			row["regexDiagnostics"] = issues
		default:
			row["opaque"] = true
		}
		rows = append(rows, row)
	}
	return storyObject{"resources": rows, "dshgo": storyObject{"issues": packDefinitionIssues(pack.manifest)}}, nil
}

func inspectPackDocument(resource storyObject, value any, raw []byte) ([]any, error) {
	obj, _ := value.(storyObject)
	switch resource["kind"] {
	case "castCard":
		if _, ok := obj["spec_version"].(string); obj["spec"] != "chara_card_v3" || !ok {
			return nil, errPackInvalid
		}
		data, _ := obj["data"].(storyObject)
		if _, ok := data["name"].(string); !ok {
			return nil, errPackInvalid
		}
		if _, err := decodeCard("", raw); err != nil {
			return nil, errPackInvalid
		}
		extensions, _ := data["extensions"].(storyObject)
		rules, _ := extensions["regex_scripts"].([]any)
		issues := []any{}
		for i, rule := range rules {
			issues = append(issues, inspectPackRegex(rule, fmt.Sprintf("$.data.extensions.regex_scripts[%d]", i)))
		}
		return issues, nil
	case "lorebook":
		targets, err := packBookPointers(obj["entries"])
		if err != nil || !mappedPackEntries(resource, targets) {
			return nil, errPackInvalid
		}
		if _, err := parseBook(raw); err != nil {
			return nil, errPackInvalid
		}
		return []any{}, nil
	default:
		if obj != nil {
			if len(packRows(resource["entries"])) > 0 && !mappedPackEntries(resource, map[string]bool{"": true}) {
				return nil, errPackInvalid
			}
			return []any{inspectPackRegex(obj, "$")}, nil
		}
		rules, ok := value.([]any)
		if !ok {
			return nil, errPackInvalid
		}
		targets := map[string]bool{}
		issues := make([]any, 0, len(rules))
		for i, rule := range rules {
			if _, ok := rule.(storyObject); ok {
				targets["/"+strconv.Itoa(i)] = true
			}
			issues = append(issues, inspectPackRegex(rule, fmt.Sprintf("$[%d]", i)))
		}
		if !mappedPackEntries(resource, targets) {
			return nil, errPackInvalid
		}
		return issues, nil
	}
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
	for _, row := range packRows(resource["entries"]) {
		ptr := row["pointer"].(string)
		if _, ok := targets[ptr]; !ok {
			return false
		}
		delete(targets, ptr)
	}
	for _, required := range targets {
		if required {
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
		} else if re, _ := compileRegex(rule[0].Pattern); re == nil {
			code, status = "unsupported-pattern", "incompatible"
		}
	}
	return storyObject{"code": code, "status": status, "path": path}
}
