// Package deepseek reads the conversation ZIP produced by the DeepSeek app.
// It never unpacks entries or resolves attachment names as local paths.
package deepseek

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

type Conversation struct {
	Title    string
	Messages []Message
	// Indices are one-based so that zero denotes the root or an empty path.
	Current int
}

type Message struct {
	Parent          int
	User, Hidden    bool
	Text, Reasoning string
	At              time.Time
}

type object = map[string]any

func str(v any) string {
	s, _ := v.(string)
	return s
}

func timestamp(v any) time.Time {
	s := str(v)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", time.DateTime, time.DateOnly} {
		if value, err := time.Parse(layout, s); err == nil {
			return value
		}
	}
	return time.Time{}
}

func items(v any) []any {
	a, _ := v.([]any)
	return a
}

func parseMessage(row object) Message {
	m := Message{User: row["role"] == "USER", At: timestamp(row["inserted_at"])}
	var body, thoughts []string
	if status, ok := row["status"].(string); ok && status != "FINISHED" && !m.User {
		m.Hidden = true
	}
	for _, f := range items(row["fragments"]) {
		part, _ := f.(object)
		text, ok := part["content"].(string)
		switch part["type"] {
		case "REQUEST", "RESPONSE", "TEMPLATE_RESPONSE":
			if ok {
				body = append(body, text)
				if part["type"] == "TEMPLATE_RESPONSE" && !m.User {
					m.Hidden = true
				}
			}
		case "THINK":
			if ok {
				thoughts = append(thoughts, text)
			}
		case "FILE":
			if m.User {
				for _, ref := range items(part["files"]) {
					file, _ := ref.(object)
					if name, ok := file["file_name"].(string); ok {
						body = append(body, "〔"+name+"〕")
					}
				}
			}
		}
	}
	m.Text = strings.TrimSpace(strings.Join(body, "\n\n"))
	m.Reasoning = strings.TrimSpace(strings.Join(thoughts, "\n\n"))
	return m
}

type record struct {
	id           int64
	parent       *record
	message      Message
	depth, index int
}

func number(value any) (int64, bool) {
	n, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	id, err := n.Int64()
	return id, err == nil
}

func conversation(raw object) Conversation {
	var order []*record
	records := map[int64]*record{}
	parents := map[int64]int64{}
	var newest *record
	for _, item := range items(raw["messages"]) {
		row, _ := item.(object)
		id, ok := number(row["id"])
		if !ok {
			continue
		}
		r := records[id]
		if r == nil {
			r = &record{id: id}
			records[id] = r
			order = append(order, r)
			if newest == nil || id > newest.id {
				newest = r
			}
		}
		r.message = parseMessage(row)
		if parent, ok := number(row["parent_id"]); ok {
			parents[id] = parent
		} else {
			delete(parents, id)
		}
	}
	for id, parent := range parents {
		records[id].parent = records[parent]
	}
	current := newest
	selected := false
	if id, ok := number(raw["current_message_id"]); ok && records[id] != nil {
		current, selected = records[id], true
	}
	current = nearest(current)
	kept := order[:0]
	for _, r := range order {
		if r.message.Text == "" {
			continue
		}
		r.parent = nearest(r.parent)
		kept = append(kept, r)
	}
	// Visit in archive order to break cycles consistently with the original
	// client. Parents must precede children in the local tree.
	for _, r := range kept {
		assignDepth(r)
	}
	slices.SortFunc(kept, func(a, b *record) int {
		if d := cmp.Compare(a.depth, b.depth); d != 0 {
			return d
		}
		return cmp.Compare(a.id, b.id)
	})
	result := Conversation{Title: strings.Join(strings.Fields(str(raw["title"])), " ")}
	for i, r := range kept {
		r.index = i + 1
		if r.parent != nil {
			r.message.Parent = r.parent.index
		}
		result.Messages = append(result.Messages, r.message)
	}
	if current != nil {
		result.Current = current.index
	} else if !selected {
		result.Current = len(kept)
	}
	return result
}

// Failed replies with no text disappear. Compress each skipped chain so that
// a large family of siblings with the same missing parent stays linear.
func nearest(r *record) *record {
	var skipped []*record
	for r != nil && r.message.Text == "" {
		skipped = append(skipped, r)
		r, r.parent = r.parent, nil
	}
	for _, n := range skipped {
		n.parent = r
	}
	return r
}

func assignDepth(r *record) {
	var chain []*record
	for r != nil && r.depth == 0 {
		chain = append(chain, r)
		r.depth = -1
		if r.parent != nil && r.parent.depth < 0 {
			r.parent = nil
		}
		r = r.parent
	}
	depth := 0
	if r != nil {
		depth = r.depth
	}
	for _, n := range slices.Backward(chain) {
		depth++
		n.depth = depth
	}
}
