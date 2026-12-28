package tavern

import (
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// Native inspection retains distinct finding codes and positional regex
// checks. Text, script bodies and patterns stay in their source files.
type packFindings struct {
	issues, checks []any
}

func (f *packFindings) issue(code string) {
	for _, issue := range f.issues {
		if issue.(storyObject)["code"] == code {
			return
		}
	}
	f.issues = append(f.issues, storyObject{"code": code})
}

func (f *packFindings) regexIssue(check storyObject) {
	if check["status"] != "compatible" {
		f.issue(check["code"].(string))
	}
}

func (f *packFindings) rule(raw any, path string, standalone bool) {
	check := inspectPackRegex(raw, path)
	f.checks = append(f.checks, check)
	rule, ok := raw.(storyObject)
	if !ok {
		// Only objects have individual reports in a standalone regex list.
		// Nonobjects are still visible through their positional diagnostics.
		if !standalone {
			f.issue("invalid-rule")
		}
		return
	}
	if presetTruthy(rule["markdownOnly"]) {
		f.text(rule["replaceString"])
	}
	if standalone {
		f.regexIssue(check)
	}
}

func (f *packFindings) card(data storyObject) {
	for _, key := range []string{"description", "personality", "scenario", "first_mes", "mes_example",
		"system_prompt", "post_history_instructions", "creator_notes"} {
		f.text(data[key])
	}
	for _, key := range []string{"alternate_greetings", "group_only_greetings"} {
		items, _ := data[key].([]any)
		for _, text := range items {
			f.text(text)
		}
	}
	notes, _ := data["creator_notes_multilingual"].(storyObject)
	for _, key := range storyKeys(notes) {
		f.text(notes[key])
	}
	ext, _ := data["extensions"].(storyObject)
	rules, ok := ext["regex_scripts"].([]any)
	if !ok && ext["regex_scripts"] != nil {
		f.issue("invalid-rule-list")
	}
	for i, rule := range rules {
		f.rule(rule, fmt.Sprintf("$.data.extensions.regex_scripts[%d]", i), false)
	}
	helper, _ := ext["tavern_helper"].(storyObject)
	f.helpers(helper["scripts"])
	if vars, _ := helper["variables"].(storyObject); len(vars) > 0 {
		f.issue("helper-variables-not-applied")
	}
	f.helpers(ext["TavernHelper_scripts"])
	depth, _ := ext["depth_prompt"].(storyObject)
	f.text(depth["prompt"])
	if raw := data["character_book"]; raw != nil {
		book, ok := raw.(storyObject)
		if !ok {
			f.issue("invalid-world-book")
		} else {
			targets, _ := packBookPointers(book["entries"])
			f.book(book, "$.data.character_book", targets)
		}
	}
}

func (f *packFindings) helpers(raw any) {
	for _, row := range packRows(raw) {
		children := row["scripts"]
		if children == nil {
			children = row["children"]
		}
		if _, ok := children.([]any); ok || row["type"] == "folder" {
			f.helpers(children)
			continue
		}
		content, _ := row["content"].(string)
		src, _ := row["src"].(string)
		if trimWorldSpace(content) != "" || trimWorldSpace(src) != "" {
			f.issue("helper-script-not-executed")
		}
	}
}

var packEventAttr = regexp.MustCompile(`^on(click|dblclick|load|error|input|change|submit|reset|focus|blur|key(down|up|press)|mouse(over|out|move|down|up)|pointer(down|up)|contextmenu|animation(start|end)|transitionend|dragstart|drop)$`)

// Tokenize display fields only. Neither tag attributes nor script sources
// are URLs to resolve, and a literal script example in a comment is inert.
func (f *packFindings) text(raw any) {
	text, _ := raw.(string)
	if !strings.Contains(text, "<") {
		return
	}
	z := html.NewTokenizer(strings.NewReader(text))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return
		case html.StartTagToken, html.SelfClosingTagToken:
			tag := z.Token()
			if tag.DataAtom == 0 {
				continue
			}
			var mime, src string
			for _, attr := range tag.Attr {
				value := trimWorldSpace(attr.Val)
				switch attr.Key {
				case "type":
					mime = strings.ToLower(value)
				case "src", "href", "action", "formaction":
					if attr.Key == "src" {
						src = value
					}
					if strings.HasPrefix(strings.ToLower(value), "javascript:") {
						f.issue("javascript-url-not-executed")
					}
				default:
					if value != "" && packEventAttr.MatchString(attr.Key) {
						f.issue("event-script-not-executed")
					}
				}
			}
			if tag.Data == "script" {
				switch mime {
				case "", "module", "text/javascript", "application/javascript", "text/ecmascript", "application/ecmascript":
					if src != "" || z.Next() == html.TextToken && trimWorldSpace(string(z.Text())) != "" {
						f.issue("embedded-script-not-executed")
					}
				}
			}
		}
	}
}
