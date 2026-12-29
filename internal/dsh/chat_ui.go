package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"strings"
	"time"
)

// Only presentation flags and insertable text cross this boundary. Never
// forward the Host's raw configuration or executable action descriptors.
type hiddenChatUI struct {
	starters         chatStarters
	QuickActions     chatQuickActions `json:"quickActions,omitzero"`
	TurnFooter       bool             `json:"turnFooter"`
	TokenCount       bool             `json:"tokenCount"`
	ReasoningDetails bool             `json:"reasoningDetails,omitempty"`
	ActivityStrip    bool             `json:"activityStrip,omitempty"`
	WhaleTail        bool             `json:"whaleTail,omitempty"`
	TodoPill         bool             `json:"todoPill,omitempty"`
	GoalBar          bool             `json:"goalBar,omitempty"`
	PluginCapsule    bool             `json:"pluginCapsule,omitempty"`
}

const chatUIBytes = 64 << 10

func parseChatUI(text string) (hiddenChatUI, bool) {
	var hidden hiddenChatUI
	if len(text) > chatUIBytes {
		return hidden, false
	}
	text = strings.TrimPrefix(text, "\ufeff")
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(text), &fields) != nil || string(fields["version"]) != "1" {
		return hidden, false
	}
	// The v1 depth limit includes ignored fields and earlier duplicate keys.
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	depth := 0
	for {
		token, err := decoder.Token()
		if err != nil {
			return hidden, false
		}
		switch token {
		case json.Delim('{'), json.Delim('['):
			depth++
			if depth > 32 {
				return hidden, false
			}
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
		if depth == 0 {
			break
		}
	}
	hidden.QuickActions = parseQuickActions(fields["composer"])
	copy(hidden.starters[:], uiTextActions(fields["emptyState"], "suggestions", len(hidden.starters)))
	var hide []any
	if json.Unmarshal(fields["hide"], &hide) == nil {
		for _, key := range hide {
			switch key {
			case "turnFooter":
				hidden.TurnFooter = true
			case "tokenCount":
				hidden.TokenCount = true
			case "reasoningDetails":
				hidden.ReasoningDetails = true
			case "activityStrip":
				hidden.ActivityStrip = true
			case "whaleTail":
				hidden.WhaleTail = true
			case "todoPill":
				hidden.TodoPill = true
			case "goalBar":
				hidden.GoalBar = true
			case "pluginCapsule":
				hidden.PluginCapsule = true
			}
		}
	}
	return hidden, true
}

func hostFolder(dir string) bool {
	// Host paths use the Host OS, not the client's. Never guess from the
	// desktop home, a relative workspace path, or a network share.
	drive := len(dir) > 3 && dir[1:3] == ":/" && (dir[0] >= 'A' && dir[0] <= 'Z' || dir[0] >= 'a' && dir[0] <= 'z')
	return (drive || strings.HasPrefix(dir, "/")) && path.Clean(dir) == dir
}

func chatUIPath(skills []skillInfo, home string) string {
	for _, skill := range skills {
		if skill.Name != "dsh-go-ui" {
			continue
		}
		file := strings.TrimRight(strings.ReplaceAll(skill.Path, "\\", "/"), "/")
		dir, ok := strings.CutSuffix(strings.TrimSuffix(file, "/SKILL.md"), "/skills/dsh-go-ui")
		if ok && hostFolder(dir) {
			return dir + "/dsh-go/ui.json"
		}
		break
	}
	home = strings.TrimRight(strings.ReplaceAll(home, "\\", "/"), "/")
	if !hostFolder(home) {
		return ""
	}
	return home + "/.dsh/dsh-go/ui.json"
}

// A broken file keeps the last good flags. Removal resets them. A refused
// session read cannot turn into another path or a local filesystem read.
func (c *Client) readChatUI(ctx context.Context, id, file string) (hiddenChatUI, bool, error) {
	var body strings.Builder
	var version string
	var empty hiddenChatUI
	offset := int64(1)
	for pages := 0; pages < 16; pages++ {
		value, err := c.Call(ctx, "workspaceFiles/read", object{
			"workspaceFileScopeId": id, "path": file,
			"range": object{"offset": offset, "limit": 5000},
		})
		if err != nil {
			if remote, ok := errors.AsType[*RemoteError](err); ok {
				switch remote.Code {
				case "workspace-file/not-found", "workspace-file/not-regular-file":
					return empty, true, nil
				case "workspace-file/too-large", "workspace-file/not-text":
					return empty, false, nil
				}
			}
			return empty, false, err
		}
		page := obj(value)
		text, ok := page["text"].(string)
		size, _ := integer(page["bytes"])
		if !ok || size > chatUIBytes || body.Len()+len(text) > chatUIBytes {
			return empty, false, nil
		}
		if offset > 1 {
			if version == "" || version != str(page["version"]) {
				return empty, false, nil
			}
			body.WriteByte('\n')
		}
		version = str(page["version"])
		body.WriteString(text)
		if page["eof"] == true {
			hidden, valid := parseChatUI(body.String())
			return hidden, valid, nil
		}
		lines, _ := integer(page["lines"])
		start, _ := integer(page["offset"])
		if lines < 1 || lines > 5000 || start != offset || body.Len() >= chatUIBytes {
			return empty, false, nil
		}
		offset += lines
	}
	return empty, false, nil
}

// WatchChatUI follows one active chat's Host, using the existing ready mux.
// A replacement snapshot attaches its own observer with a different scope.
func (c *Client) WatchChatUI(ctx context.Context, id string, emit func(any)) error {
	return c.watchChatUI(ctx, id, nil, emit)
}

func (c *Client) watchChatUI(ctx context.Context, id string, changed <-chan struct{}, emit func(any)) error {
	m := c.signalMux()
	if m == nil || id == "" {
		return errDisconnected
	}
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	skills, _ := c.sessionSkills(ctx, id)
	file := chatUIPath(skills, m.home)
	if file == "" {
		return nil
	}
	var previous any
	read := func() bool {
		hidden, valid, err := c.readChatUI(ctx, id, file)
		if err != nil || ctx.Err() != nil || c.signalMux() != m {
			return false
		}
		select {
		case <-changed:
			return false
		default:
		}
		var next any
		if changed != nil {
			// Only the new-chat observer follows the list's chosen session.
			next = hidden.starters
		} else {
			hidden.starters = chatStarters{}
			next = hidden
		}
		if valid && next != previous {
			emit(next)
			previous = next
		}
		return true
	}
	if !read() {
		return nil
	}
	wake := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = c.Subscribe(ctx, "workspaceFiles/changes", object{"workspaceFileScopeId": id, "path": file}, func(item any) {
			switch obj(item)["kind"] {
			case "ready", "change":
				select {
				case wake <- struct{}{}:
				default:
				}
			}
		})
	}()
	var next <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
			return nil
		case <-m.done:
			return errDisconnected
		case <-done:
			done = nil
			if next == nil {
				next = time.After(time.Minute)
			}
		case <-wake:
			next = time.After(300 * time.Millisecond)
		case <-next:
			if !read() {
				return nil
			}
			next = nil
			if done == nil {
				next = time.After(time.Minute)
			}
		}
	}
}
