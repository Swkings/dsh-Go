package tavern

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"time"
	"unicode/utf8"
)

func messageRow(name, text string, user bool) fields {
	return fields{"name": encoded(name), "mes": encoded(text), "is_user": encoded(user),
		"is_system": encoded(false), "send_date": encoded(time.Now().UTC().Format(time.RFC3339Nano))}
}

// ST stores the visible text in mes and the pristine candidates in swipes.
// Their strings may differ after macro expansion, and identical swipes can
// have different metadata. The selected index identifies the occurrence.
var swipeKeys = []string{"extra", "send_date", "gen_started", "gen_finished"}

// Keep the Go-only switch outside opaque ST metadata. Only an explicit
// opt-out travels with a chat, never a setting that grants permission.
const stateDisabledHeader = "dshGoWailsStateDisabled"

var errStateHeaderConflict = errors.New("tavern/state-header-conflict")

func parseTree(raw []byte) (tree, error) {
	if !utf8.Valid(raw) {
		return nil, errors.New("tavern/invalid-utf8")
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	raw = bytes.ReplaceAll(raw, []byte("\r"), []byte("\n"))
	var t tree
	parent := 0
	for i, line := range bytes.Split(raw, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var row fields
		if json.Unmarshal(line, &row) != nil || row == nil {
			return nil, fmt.Errorf("tavern/invalid-jsonl line %d", i+1)
		}
		if len(t) == 0 {
			disabled := string(row[stateDisabledHeader]) == "true"
			if disabled {
				delete(row, stateDisabledHeader)
			}
			t = append(t, node{Row: row, StateDisabled: disabled})
			continue
		}
		var message struct {
			Text      *string           `json:"mes"`
			Swipes    []string          `json:"swipes"`
			Selected  *int              `json:"swipe_id"`
			Info      []fields          `json:"swipe_info"`
			Variables []json.RawMessage `json:"variables"`
			IsUser    bool              `json:"is_user"`
			Hidden    bool              `json:"is_system"`
		}
		if json.Unmarshal(line, &message) != nil || message.Text == nil {
			return nil, fmt.Errorf("tavern/invalid-message line %d", i+1)
		}
		if message.Variables != nil {
			delete(row, "variables")
		}
		if len(message.Swipes) == 0 {
			parent = t.append(parent, row)
			t[parent].bindPortable(false)
			if err := t[parent].bindJSONLState(message.Variables, 0, 1); err != nil {
				return nil, err
			}
			continue
		}
		selected := max(0, slices.Index(message.Swipes, *message.Text))
		if message.Selected != nil {
			selected = *message.Selected
		}
		if selected < 0 || selected >= len(message.Swipes) {
			return nil, fmt.Errorf("tavern/invalid-swipe line %d", i+1)
		}
		delete(row, "swipes")
		delete(row, "swipe_id")
		delete(row, "swipe_info")
		t[parent].Next = len(t) + selected
		for k, swipe := range message.Swipes {
			n := node{Parent: parent, Row: maps.Clone(row), Swipe: swipe}
			if k < len(message.Info) {
				n.Info = message.Info[k]
			}
			if k != selected {
				n.Row["mes"] = encoded(swipe)
				for _, key := range swipeKeys {
					delete(n.Row, key)
					if value, ok := n.Info[key]; ok {
						n.Row[key] = value
					}
				}
			}
			n.bindPortable(k != selected)
			if err := n.bindJSONLState(message.Variables, k, len(message.Swipes)); err != nil {
				return nil, err
			}
			t = append(t, n)
		}
		parent = t[parent].Next
	}
	if len(t) == 0 {
		return nil, errors.New("tavern/no-header")
	}
	// ST stores timers for the selected terminal only. Attaching them to
	// the document root would leak them to every sibling on a branch switch.
	var state worldState
	if json.Unmarshal(t[0].Row["chat_metadata"], &state) == nil && (state.Timed != nil || state.Decorators != nil || state.Greeting != nil) {
		t[0].World = &worldState{}
		t[parent].World = &state
	}
	return t, t.bindHeaderVars(parent)
}

// Older trees copied the whole ST variables array to each sibling. Before
// removing or moving rows, bind each slot to its own node. Unused source
// entries after the last swipe stay at the end of the exported array.
func (t tree) splitSwipeVars() {
	for _, family := range t.children() {
		for index, i := range family {
			n := &t[i]
			var values []json.RawMessage
			if raw := n.Row["variables"]; raw == nil || json.Unmarshal(raw, &values) != nil || values == nil {
				continue
			}
			delete(n.Row, "variables")
			n.SwipeVars = []json.RawMessage{nil}
			if index < len(values) {
				n.SwipeVars[0] = values[index]
			}
			if len(values) > len(family) {
				n.SwipeVars = append(n.SwipeVars, values[len(family):]...)
			}
		}
	}
}

func (t tree) jsonl() []byte {
	children := t.children()
	out := append(encoded(t.worldHeader()), '\n')
	for i := t[0].Next; i != 0; i = t[i].Next {
		n := t[i]
		row := maps.Clone(n.Row)
		if n.System {
			row["is_system"] = encoded(true)
		}
		ways := children[n.Parent]
		variables := t.jsonlVariables(ways)
		selected := slices.Index(ways, i)
		if extra := n.variableExtra(n, variables, selected); extra != nil {
			row["extra"] = extra
		}
		if variables != nil {
			if len(n.SwipeVars) > 1 {
				variables = append(variables, n.SwipeVars[1:]...)
			}
			row["variables"] = encoded(variables)
		}
		if len(ways) > 1 || n.Info != nil || n.text("mes") != n.Swipe {
			var swipes []string
			var info []fields
			for index, option := range ways {
				alt := t[option]
				swipes = append(swipes, alt.Swipe)
				item := fields{}
				maps.Copy(item, alt.Info)
				for _, key := range swipeKeys {
					if value, ok := alt.Row[key]; ok {
						item[key] = value
					}
				}
				if extra := alt.variableExtra(n, variables, index); extra != nil {
					item["extra"] = extra
				}
				info = append(info, item)
			}
			row["swipes"] = encoded(swipes)
			row["swipe_info"] = encoded(info)
			row["swipe_id"] = encoded(selected)
		}
		out = append(out, encoded(row)...)
		out = append(out, '\n')
	}
	return out
}

// The original import stays byte-exact. A changed chat exports its active
// path and the corresponding ST swipes, never the unrelated continuations.
func (l *Library) Original(cardID, id string) ([]byte, error) {
	path, err := l.path(cardID, id)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path + ".jsonl")
}

func (l *Library) Export(cardID, id string) ([]byte, error) {
	path, err := l.path(cardID, id)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path + ".tree"); errors.Is(err, os.ErrNotExist) {
		return l.Original(cardID, id)
	}
	t, err := readTree(path)
	if err != nil {
		return nil, err
	}
	if err := t.prepareStoryExport(); err != nil {
		return nil, err
	}
	return t.jsonl(), nil
}
