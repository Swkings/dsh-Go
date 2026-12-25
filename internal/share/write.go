package share

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/Swkings/dsh-Go/internal/version"
)

// The WebView redacts before review. Never silently change edited text or
// recover omitted fields from session history when creating the file.
var unreviewed = regexp.MustCompile(`(?i)<dsh-note>|dshgo://pair\?|-----BEGIN [A-Z0-9 ]{0,40}PRIVATE KEY-----` +
	`|\b(?:sk-[\w-]{20,}|gh[opusr]_[a-z0-9]{36,}|github_pat_\w{22,}|eyJ[\w-]{8,}\.eyJ[\w-]{8,}\.[\w-]{8,})` +
	`|(?:proxy-)?authorization["']?\s*[:=]\s*["']?(?:Bearer|Basic)\s+[\w.~+/=-]+` +
	`|\b(?:set-)?cookie["']?\s*[:=]\s*["']?[a-z0-9_./+~-]+` +
	`|(?:api[_-]?key|secret|token|password|passwd|access[_-]?key|private[_-]?key|DSH_OHOS_SIGN)["']?\s*[:=]\s*["']?[a-z0-9_./+~-]+` +
	`|(?:^|[^\w.~-])/(?:home|Users)/[^/\s"'<>]+|\b[a-z]:\\Users\\[^\\/\s"<>|:*?]+|/data/(?:user/\d+|data)/[\w.]+`)

// A draft or snippet can end in the middle of an invite. Even an incomplete
// fragment may identify the sender, so don't require a valid invitation.
var socialInvite = regexp.MustCompile(`(?i)(?:https|dshgo)://go\.(?:chimneys\.ai|dshtui\.com)/f#v1\.[a-z0-9_-]`)

func ContainsSocialInvite(text string) bool {
	return socialInvite.MatchString(text)
}

func checked(value string, limit int) error {
	if len(prefix(value, limit)) < len(value) {
		return tooLarge
	}
	if unreviewed.MatchString(value) || ContainsSocialInvite(value) {
		return review
	}
	return nil
}

func reviewedEntry(e Entry, draft Draft) (Entry, error) {
	if e.T < 0 || e.D != nil && *e.D < 0 || e.More < 0 || e.Steps != nil && *e.Steps < 0 || e.Tokens != nil && *e.Tokens < 0 {
		return Entry{}, invalid
	}
	if e.Args != "" || len(e.Images)+len(e.Files)+len(e.Items) != 0 || e.Plain != "" || !draft.Thinking && e.Think != "" {
		return Entry{}, review
	}
	// Only fields displayed for this kind may enter the body, even if the
	// caller accidentally reused a replay row from an imported conversation.
	out := Entry{Type: e.Type, T: e.T}
	switch e.Type {
	case "turn":
		out.D, out.End, out.Steps, out.Tokens = e.D, e.End, e.Steps, e.Tokens
	case "user":
		out.Text, out.Source = e.Text, e.Source
	case "reply":
		out.D, out.Text, out.Think, out.Model, out.Cut = e.D, e.Text, e.Think, e.Model, e.Cut
	case "tool":
		if !draft.Tools {
			return Entry{}, review
		}
		switch e.Status {
		case "", "ok", "failed", "denied", "cancelled":
		default:
			return Entry{}, invalid
		}
		out.D, out.Name, out.Summary, out.Verb = e.D, e.Name, e.Summary, e.Verb
		out.Status, out.Result, out.More, out.Error = e.Status, e.Result, e.More, e.Error
	case "notice":
		out.Kind, out.Text = e.Kind, e.Text
	default:
		return Entry{}, review
	}
	limit := maxText
	if e.Type == "notice" {
		limit = 4000
	}
	for _, field := range []struct {
		value string
		max   int
	}{
		{out.Text, limit}, {out.Think, maxText}, {out.Source, 32}, {out.End, 32}, {out.Model, 80}, {out.Name, 80},
		{out.Summary, 500}, {out.Verb, 40}, {out.Result, maxToolText}, {out.Error, 2000}, {out.Kind, 32},
	} {
		if field.value == "" {
			continue
		}
		if err := checked(field.value, field.max); err != nil {
			return Entry{}, err
		}
	}
	return out, nil
}

// Encode creates a conversation v2, schema 1. The caller supplies exclusively
// the reviewed draft. No asset or external URL is resolved at save time.
func Encode(d Draft) ([]byte, error) {
	if len(d.Entries) > maxEntries {
		return nil, tooLarge
	}
	if len(d.Entries) == 0 || strings.TrimSpace(d.Title) == "" {
		return nil, review
	}
	if err := checked(d.Title, 120); err != nil {
		return nil, err
	}
	start := date(d.Start)
	if start == "" {
		return nil, invalid
	}
	entries := make([]Entry, 0, len(d.Entries))
	model := ""
	for _, item := range d.Entries {
		entry, err := reviewedEntry(item, d)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
		if entry.Model != "" {
			model = entry.Model
		}
	}
	body := map[string]any{
		"v": bodyVersion, "schema": schema, "kind": "conversation", "title": d.Title,
		"app": "dsh-go " + version.Version, "created": time.Now().UTC().Format(time.RFC3339Nano), "start": start, "entries": entries,
	}
	if model != "" {
		body["model"] = model
	}
	if !d.Thinking || !d.Tools {
		body["include"] = map[string]bool{"thinking": d.Thinking, "tools": d.Tools}
	}
	var payload bytes.Buffer
	enc := json.NewEncoder(&payload)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(body); err != nil {
		return nil, invalid
	}
	code, err := encodeCode(bytes.TrimSuffix(payload.Bytes(), []byte("\n")))
	if err != nil {
		return nil, err
	}
	header, err := json.Marshal(map[string]any{"dshgo": bodyVersion, "kind": "conversation", "name": d.Title, "code": code})
	if err != nil {
		return nil, invalid
	}
	if len(header)+1 > maxFile {
		return nil, tooLarge
	}
	return append(header, '\n'), nil
}
