package tavern

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Read stored rows, including disabled entries and earlier declarations of
// duplicate V3 ids. Only the surviving rows require a stable resource mapping.
func (f *packFindings) book(book storyObject, path string, targets map[string]bool) {
	for _, key := range []string{"scan_depth", "token_budget", "recursive_scanning"} {
		value, exists := book[key]
		if !exists {
			continue
		}
		_, flag := value.(bool)
		switch {
		case key == "recursive_scanning" && flag:
			f.issue("wi-book-recursion-setting-ignored")
		case !storyNumber(value):
			f.issue("wi-invalid-book-field")
		case key == "scan_depth":
			f.issue("wi-book-scan-depth-ignored")
		case key == "token_budget":
			f.issue("wi-book-token-budget-ignored")
		default:
			f.issue("wi-invalid-book-field")
		}
	}
	if targets == nil {
		// A malformed embedded book is preserved with the card. A standalone
		// book with no usable entry mapping already failed admission.
		switch book["entries"].(type) {
		case storyObject, []any:
			f.issue("wi-invalid-entry")
		default:
			f.issue("wi-invalid-entries")
		}
		f.checks = append(f.checks, storyObject{"path": path, "status": "skipped", "code": "invalid-world-book"})
		return
	}
	switch entries := book["entries"].(type) {
	case []any:
		for i, raw := range entries {
			f.entry(raw.(storyObject), fmt.Sprintf("%s.entries[%d]", path, i), true)
			if !targets["/entries/"+strconv.Itoa(i)] {
				f.issue("wi-shadowed-entry")
			}
		}
	case storyObject:
		keys := storyKeys(entries)
		orderWorldKeys(keys)
		for _, key := range keys {
			quoted, _ := directJSON(key)
			f.entry(entries[key].(storyObject), path+".entries["+quoted+"]", false)
		}
	}
}

func (f *packFindings) entry(row storyObject, path string, v3 bool) {
	primary, secondary, automation := "key", "keysecondary", "automationId"
	options := row
	ext, _ := row["extensions"].(storyObject)
	if v3 {
		primary, secondary, automation = "keys", "secondary_keys", "automation_id"
		options = ext
	}
	useRegex := row["use_regex"] == true
	for _, key := range []string{primary, secondary} {
		keys, ok := row[key].([]any)
		if !ok && row[key] != nil {
			f.issue("wi-invalid-key-list")
		}
		for i, item := range keys {
			text, ok := item.(string)
			if !ok {
				f.issue("wi-invalid-key")
				continue
			}
			f.keyword(text, fmt.Sprintf("%s.%s[%d]", path, key, i), useRegex, key == secondary)
		}
	}
	if ext == nil && row["extensions"] != nil {
		f.issue("wi-invalid-extensions")
	} else if !v3 && len(ext) > 0 {
		f.issue("wi-unknown-field-preserved")
	}
	if value := options["vectorized"]; value == true {
		f.issue("wi-vector-activation-unavailable")
	} else if value != nil && value != false {
		f.issue("wi-invalid-vector-flag")
	}
	if id, ok := options[automation].(string); id != "" {
		f.issue("wi-automation-unavailable")
	} else if !ok && options[automation] != nil {
		f.issue("wi-invalid-automation-id")
	}
	if v, ok := row["priority"]; v3 && ok {
		if storyNumber(v) {
			f.issue("wi-entry-priority-ignored")
		} else {
			f.issue("wi-invalid-entry-priority")
		}
	}
	content, ok := row["content"].(string)
	if !ok && row["content"] != nil {
		f.issue("wi-invalid-content")
	}
	f.headerKeys(content, path+".content", useRegex)
	f.text(content)
}

func (f *packFindings) headerKeys(content, path string, useRegex bool) {
	for line := 1; strings.HasPrefix(content, "@@"); line++ {
		raw := content
		content = ""
		if end := strings.IndexAny(raw, "\r\n"); end >= 0 {
			content = raw[end+1:]
			if raw[end] == '\r' {
				content = strings.TrimPrefix(content, "\n")
			}
			raw = raw[:end]
		}
		body, fallback := strings.CutPrefix(raw[2:], "@")
		name, value, _ := strings.Cut(strings.ReplaceAll(body, "\t", " "), " ")
		if name != "additional_keys" && name != "exclude_keys" {
			continue
		}
		if name == "exclude_keys" && useRegex {
			f.issue("wi-regex-exclude-ignored")
			continue
		}
		keys := strings.Split(value, ",")
		for i, key := range keys {
			keys[i] = trimWorldSpace(key)
		}
		if slices.Contains(keys, "") {
			f.issue("wi-invalid-decorator-value")
			continue
		}
		for i, key := range keys {
			if check := f.keyword(key, path, useRegex, true); check != nil {
				check["line"], check["decorator"], check["keyIndex"] = line, name, i
				if fallback {
					check["fallback"] = true
				}
			}
		}
	}
}

var packMacroAlias = regexp.MustCompile(`(?i)<(USER|BOT|CHAR|GROUP|CHARIFNOTGROUP)>`)

func (f *packFindings) keyword(text, path string, useRegex, conditional bool) storyObject {
	if !useRegex {
		text = trimWorldSpace(text)
	}
	code, status := "compiled", "compatible"
	if strings.Contains(text, "{{") || packMacroAlias.MatchString(text) {
		code, status = "runtime-check", "deferred"
	} else {
		pattern := text
		if !useRegex || strings.HasPrefix(text, "/") {
			end := packLiteralEnd(text)
			if end < 0 {
				if !useRegex {
					return nil
				}
				code, status = "invalid-literal", "incompatible"
			} else {
				pattern = strings.Replace(text[1:end], `\/`, "/", 1)
			}
		}
		if len(text) > regexInput {
			code, status = "pattern-limit", "skipped"
		} else if status == "compatible" {
			if _, err := regexp.Compile(pattern); err != nil {
				code, status = "incompatible-pattern", "incompatible"
			}
		}
	}
	check := storyObject{"code": code, "status": status, "path": path}
	if conditional {
		check["conditional"] = true
	}
	f.checks = append(f.checks, check)
	return check
}

// A malformed slash literal remains plain text in native mode. With
// use_regex it is an error rather than a keyword fallback.
func packLiteralEnd(text string) int {
	end := strings.LastIndexByte(text, '/')
	if end < 2 || text[0] != '/' {
		return -1
	}
	flags := text[end+1:]
	for i, flag := range flags {
		if !strings.ContainsRune("gimsuy", flag) || strings.ContainsRune(flags[:i], flag) {
			return -1
		}
	}
	for i := 1; i < end; i++ {
		if text[i] == '/' && text[i-1] != '\\' {
			return -1
		}
	}
	return end
}
