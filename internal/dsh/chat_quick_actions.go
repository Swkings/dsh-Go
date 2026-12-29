package dsh

import (
	"bytes"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

type quickText struct {
	Label string `json:"label"`
	Text  string `json:"text"`
}

// The v1 limit also makes subscriptions comparable without retaining raw JSON.
type chatQuickActions [8]quickText

func (a chatQuickActions) MarshalJSON() ([]byte, error) {
	n := 0
	for n < len(a) && a[n].Label != "" {
		n++
	}
	return json.Marshal(a[:n])
}

var (
	quickBreaks       = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ", "\t", " ")
	quickControls     = regexp.MustCompile(`[\p{Cc}\x{2028}\x{2029}]`)
	quickBodyControls = regexp.MustCompile(`[\x00-\x08\x0b-\x1f\x7f-\x{9f}]`)
	quickReserved     = regexp.MustCompile(
		`(?i)^/|[\s\p{Z}]/[a-z0-9:._-]+(?:$|[\s\p{Z}])|://|[\s\p{Z}]//|\bwww\.|` +
			`\b(?:https?|mailto|file|javascript|data|dshgo|tel):|<dsh-note>|\[dsh-ui reply\]|[\x{202a}-\x{202e}\x{2066}-\x{2069}]`)
	quickCommand = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9:._-]{0,63}$`)
	quickHTTPS   = regexp.MustCompile(`^(?i:https)://([A-Za-z0-9-]+\.)*[A-Za-z0-9-]+(:[0-9]{1,5})?([/?#][^\s\p{Z}]*)?$`)
)

func trimUI(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == '\ufeff' })
}

func parseQuickActions(raw json.RawMessage) (out chatQuickActions) {
	if len(raw) == 0 {
		return
	}
	var composer object
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&composer) != nil {
		return
	}
	count, n := 0, 0
	for _, value := range list(composer["quickActions"]) {
		if count == len(out) {
			break
		}
		item := obj(value)
		label := trimUI(quickControls.ReplaceAllString(quickBreaks.Replace(str(item["label"])), ""))
		if label == "" {
			continue
		}
		action := obj(item["action"])
		if action["type"] != "send" {
			if occupiesQuickSlot(action) {
				count++
			}
			continue
		}
		text := strings.ReplaceAll(strings.ReplaceAll(str(action["text"]), "\r\n", "\n"), "\r", "\n")
		text = trimUI(quickBodyControls.ReplaceAllString(text, ""))
		if text == "" || utf8.RuneCountInString(text) > 2000 {
			continue
		}
		count++
		if privacy.UnsafeLabel(label) || privacy.Sensitive(text) || quickReserved.MatchString(label) || quickReserved.MatchString(text) {
			continue
		}
		runes := []rune(label)
		out[n] = quickText{Label: trimUI(string(runes[:min(len(runes), 10)])), Text: text}
		n++
	}
	return
}

// Other valid items consume a slot in the original client. Filtering before
// the limit would expose ninth and later actions the author never saw.
func occupiesQuickSlot(action object) bool {
	switch action["type"] {
	case "open":
		switch action["page"] {
		case "session-detail", "artifacts", "files", "terminal", "export", "jobs", "plan-goal", "skills", "subagents",
			"reference", "schedules", "permission", "agent-presets", "models", "subagent-settings", "agent-loop",
			"shell-settings", "web-search", "plugins", "plugin-inventory", "cordis", "agent-team", "cot-translation",
			"voice-input", "forum", "community", "ds-bot", "share-profile", "search", "notifications", "workspaces",
			"general", "account", "remote", "phone", "system-actions", "engine", "diagnostics", "web", "new-chat",
			"settings":
			return true
		}
	case "command":
		if !quickCommand.MatchString(strings.TrimPrefix(trimUI(str(action["name"])), "/")) {
			return false
		}
		raw, present := action["args"]
		args, ok := raw.(string)
		return !present || ok && !strings.ContainsAny(args, "\r\n") && utf8.RuneCountInString(trimUI(quickControls.ReplaceAllString(args, ""))) <= 500
	case "link":
		link := trimUI(str(action["url"]))
		if len(utf16.Encode([]rune(link))) > 2000 || !quickHTTPS.MatchString(link) {
			return false
		}
		_, err := url.PathUnescape(link)
		return err == nil
	}
	return false
}
