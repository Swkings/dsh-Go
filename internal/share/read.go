package share

import (
	"bytes"
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// Leave nested plugin data opaque. In particular, untrusted tool arguments
// never become objects for the WebView to merge or pass to a backend.
type object map[string]json.RawMessage

func asObject(raw []byte) object {
	var obj object
	if json.Unmarshal(raw, &obj) != nil {
		return nil
	}
	return obj
}

func text(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

func number(raw json.RawMessage) *int64 {
	if len(raw) == 0 {
		return nil
	}
	n, err := strconv.ParseFloat(string(raw), 64)
	if err != nil || n < 0 || n > 1<<53-1 {
		return nil
	}
	v := int64(math.Round(n))
	return &v
}

func millis(raw json.RawMessage) int64 {
	if n := number(raw); n != nil {
		return *n
	}
	return 0
}

func date(s string) string {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", time.DateOnly} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC().Format(time.RFC3339Nano)
		}
	}
	return ""
}

// Both Dart and the web viewer count UTF-16 code units and keep intact pairs.
func prefix(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for i, r := range s {
		max -= utf16.RuneLen(r)
		if max < 0 {
			return s[:i]
		}
	}
	return s
}

func cut(raw json.RawMessage, max int) string {
	s := text(raw)
	if short := prefix(s, max); len(short) < len(s) {
		return short + "…"
	}
	return s
}

func line(raw json.RawMessage, max int) string {
	s := strings.Join(strings.Fields(text(raw)), " ")
	if len(prefix(s, max)) < len(s) {
		return prefix(s, max-1) + "…"
	}
	return s
}

func readBody(body []byte) (*Replay, error) {
	raw := asObject(body)
	v, err := strconv.Atoi(string(raw["v"]))
	if err != nil || v < 1 {
		return nil, invalid
	}
	if v > bodyVersion {
		return nil, newer
	}
	if text(raw["kind"]) != "conversation" {
		return nil, wrongKind
	}
	s, err := strconv.Atoi(string(raw["schema"]))
	if err != nil || s < 1 {
		return nil, invalid
	}
	if s > schema {
		return nil, newer
	}
	start := date(text(raw["start"]))
	if start == "" {
		return nil, invalid
	}
	include := asObject(raw["include"])
	result := &Replay{
		V: v, Schema: s, Title: line(raw["title"], 120), Start: start,
		App: line(raw["app"], 40), Model: line(raw["model"], 80), Created: date(text(raw["created"])),
		Thinking: string(include["thinking"]) != "false", Tools: string(include["tools"]) != "false",
		Entries: []Entry{},
	}
	if r := asObject(raw["range"]); r != nil {
		from, to, of := number(r["from"]), number(r["to"]), number(r["of"])
		if from != nil && to != nil && of != nil {
			result.Range = &Range{From: *from, To: *to, Of: *of}
		}
	}
	rows, err := array(raw["entries"])
	if err != nil {
		return nil, err
	}
	for i := 0; rows.More(); i++ {
		if i >= maxEntries {
			return nil, tooLarge
		}
		var row object
		if rows.Decode(&row) != nil || row == nil {
			return nil, invalid
		}
		if e := readEntry(row); e.Type != "" {
			result.Entries = append(result.Entries, e)
		}
	}
	return result, nil
}

func array(raw json.RawMessage) (*json.Decoder, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	if token, _ := d.Token(); token != json.Delim('[') {
		return nil, invalid
	}
	return d, nil
}

func children(raw json.RawMessage, limit int, add func(object)) {
	d, err := array(raw)
	if err != nil {
		return
	}
	for i := 0; i < limit && d.More(); i++ {
		var item object
		if d.Decode(&item) == nil && item != nil {
			add(item)
		}
	}
}

var imageID = regexp.MustCompile("^[A-Za-z0-9_-]{8,32}$")

func readEntry(row object) Entry {
	e := Entry{Type: text(row["type"]), T: millis(row["t"])}
	switch e.Type {
	case "turn":
		e.D, e.End, e.Steps, e.Tokens = number(row["d"]), cut(row["end"], 32), number(row["steps"]), number(row["tokens"])
	case "user":
		e.Text, e.Source = cut(row["text"], maxText), cut(row["source"], 32)
		children(row["images"], 20, func(img object) {
			if id := text(img["id"]); imageID.MatchString(id) {
				e.Images = append(e.Images, ImageRef{ID: id, W: number(img["w"]), H: number(img["h"]), Name: cut(img["name"], 200)})
			}
		})
		children(row["files"], 20, func(file object) {
			if name := cut(file["name"], 200); name != "" {
				e.Files = append(e.Files, FileRef{Name: name, Size: number(file["size"])})
			}
		})
	case "reply":
		e.D, e.Text, e.Think = number(row["d"]), cut(row["text"], maxText), cut(row["think"], maxText)
		e.Plain, e.Model, e.Cut = cut(row["plain"], maxText), cut(row["model"], 80), string(row["cut"]) == "true"
	case "tool":
		e.D, e.Name = number(row["d"]), cut(row["name"], 80)
		if e.Name == "" {
			e.Name = "tool"
		}
		e.Status = text(row["status"])
		switch e.Status {
		case "failed", "denied", "cancelled":
		default:
			e.Status = "ok"
		}
		e.Summary, e.Verb = cut(row["summary"], 500), cut(row["verb"], 40)
		e.Result, e.More, e.Error = cut(row["result"], maxToolText), millis(row["more"]), cut(row["error"], 2000)
		if args := row["args"]; len(args) > 0 && args[0] == '{' {
			e.Args = string(args)
		}
	case "notice":
		e.Kind, e.Text = cut(row["kind"], 32), cut(row["text"], 4000)
		if e.Kind == "" {
			e.Kind = "error"
		}
	case "todos":
		children(row["items"], 200, func(todo object) {
			if value := cut(todo["text"], 500); value != "" {
				status := cut(todo["status"], 20)
				if status == "" {
					status = "pending"
				}
				e.Items = append(e.Items, Todo{Text: value, Status: status})
			}
		})
	case "goal":
		e.Text, e.Phase = cut(row["text"], 4000), cut(row["phase"], 20)
	case "command":
		e.Line, e.Text = cut(row["line"], 2000), cut(row["text"], 8000)
		if e.Line == "" {
			e.Line = "/"
		}
		ok := string(row["ok"]) != "false"
		e.OK = &ok
	default:
		return Entry{}
	}
	return e
}
