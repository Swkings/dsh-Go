package tavern

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Node zero holds the document header. A parent remembers its own choice,
// so switching back to a sibling restores the entire path beneath it.
type node struct {
	PackStateGrant       *packEventGrant `json:",omitempty"`
	PackPromptGrant      *packEventGrant `json:",omitempty"`
	PackPromptProof      []string        `json:",omitempty"`
	LegacyPromptCheck    string          `json:",omitempty"`
	LegacyPackEventAudit bool            `json:",omitempty"`
	LegacyStoryAudit     bool            `json:",omitempty"`

	LegacyStories  map[string]legacyPackStory   `json:",omitempty"`
	PackEvents     map[string]packEventSnapshot `json:",omitempty"`
	PackStates     map[string]packStateSnapshot `json:",omitempty"`
	PackStories    map[string]packStorySnapshot `json:",omitempty"`
	Runs           []AgentRun                   `json:",omitempty"`
	StateDisabled  bool                         `json:",omitempty"`
	SecretHistory  *secretHistory               `json:",omitempty"`
	ProtectedState bool                         `json:",omitempty"`
	FullState      bool                         `json:",omitempty"`
	Director       *directorSettings            `json:",omitempty"`
	Memories       *directorMemories            `json:",omitempty"`
	Remember       *rememberCollection          `json:",omitempty"`
	RollEnabled    bool                         `json:",omitempty"`
	RollRevision   uint64                       `json:",omitempty"`
	RollTurns      []string                     `json:",omitempty"`
	DirectorEvent  string                       `json:",omitempty"`
	Usage          *ReportedUsage               `json:",omitempty"`
	Revision       uint64                       `json:",omitempty"` // Tree operations only, kept on the header.
	Deleted        bool                         `json:",omitempty"`
	Group          *Group                       `json:",omitempty"`
	SpeakerID      string                       `json:",omitempty"`
	Parent         int
	Next           int
	Row            fields
	Swipe          string
	Info           fields
	SwipeVars      []json.RawMessage `json:",omitempty"`
	Title          string            `json:",omitempty"`
	Books          *[]string         `json:",omitempty"`
	World          *worldState       `json:",omitempty"`
	WorldConfig    *worldConfig      `json:",omitempty"`
	Overrides      GenerationParams  `json:",omitzero"`
	Prompts        *PromptChoice     `json:",omitempty"`
	Regex          *regexProfile     `json:",omitempty"`
	System         bool              `json:",omitempty"`
	Narrator       bool              `json:",omitempty"`
}

type tree []node

type Choice struct {
	Node    int    `json:"node"`
	Label   string `json:"label"`
	Preview string `json:"preview"`
}

type Branch struct {
	Narrator  bool     `json:"narrator,omitempty"`
	SpeakerID string   `json:"speakerId,omitempty"`
	Display   *string  `json:"display,omitempty"`
	Node      int      `json:"node"`
	Speaker   string   `json:"speaker,omitempty"`
	Choices   []Choice `json:"choices"`
}

var errNode = errors.New("tavern/unknown-branch")

func (n node) text(key string) string {
	var value string
	json.Unmarshal(n.Row[key], &value)
	return value
}

func (n node) hidden() bool { return string(n.Row["is_system"]) == "true" }

func (n node) visible() bool { return !n.Deleted && !n.System && !n.hidden() }

func (n node) role() string {
	if string(n.Row["is_user"]) == "true" {
		return "user"
	}
	return "assistant"
}

func (n node) label() string {
	var extra struct {
		DSHGo struct{ BranchName string }
	}
	json.Unmarshal(n.Row["extra"], &extra)
	return extra.DSHGo.BranchName
}

func (n node) rename(label string) error {
	extra, own := fields{}, fields{}
	if value := n.Row["extra"]; value != nil && string(value) != "null" {
		if json.Unmarshal(value, &extra) != nil {
			return errors.New("tavern/invalid-extra")
		}
	}
	if value := extra["dshgo"]; value != nil && string(value) != "null" {
		if json.Unmarshal(value, &own) != nil {
			return errors.New("tavern/invalid-extra")
		}
	}
	if label = strings.TrimSpace(label); label == "" {
		delete(own, "branchName")
	} else {
		own["branchName"] = encoded(label)
	}
	extra["dshgo"] = encoded(own)
	n.Row["extra"] = encoded(extra)
	return nil
}

func (t tree) children() [][]int {
	groups := make([][]int, len(t))
	for i := 1; i < len(t); i++ {
		if t[i].Deleted {
			continue
		}
		p := t[i].Parent
		groups[p] = append(groups[p], i)
	}
	return groups
}

func (t tree) chat(id string) Chat {
	out := Chat{
		RememberPending: t.rememberCount(),
		DirectorEnabled: t[0].Director != nil && t[0].Director.Enabled,
		ID:              id, Group: t[0].Group, Title: t[0].Title, User: t[0].user(),
		Messages: []Message{}, Branches: []Branch{},
	}
	children := t.children()
	leaf := 0
	for i := t[0].Next; i != 0; i = t[i].Next {
		leaf = i
		n := t[i]
		if !n.visible() {
			continue
		}
		out.Messages = append(out.Messages, Message{n.role(), n.text("mes")})
		branch := Branch{Node: i, SpeakerID: n.SpeakerID, Speaker: n.text("name"), Narrator: n.isNarrator()}
		for _, sibling := range children[n.Parent] {
			alt := t[sibling]
			if alt.visible() {
				preview := []rune(alt.text("mes"))
				branch.Choices = append(branch.Choices, Choice{sibling, alt.label(), string(preview[:min(48, len(preview))])})
			}
		}
		out.Branches = append(out.Branches, branch)
	}
	for _, i := range children[leaf] {
		if n := t[i]; n.visible() {
			preview := []rune(n.text("mes"))
			out.Continuations = append(out.Continuations, Choice{i, n.label(), string(preview[:min(48, len(preview))])})
		}
	}
	return out
}

func (t *tree) append(parent int, row fields) int {
	current := len(*t)
	(*t)[0].Revision++
	(*t)[parent].Next = current
	n := node{Row: row, Parent: parent}
	n.Swipe = n.text("mes")
	*t = append(*t, n)
	return current
}

func (l *Library) path(cardID, id string) (string, error) {
	if !idPattern.MatchString(id) {
		return "", errors.New("tavern/invalid-id")
	}
	dir, err := l.directory(cardID)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, id), nil
}

func readTree(path string) (tree, error) {
	raw, err := os.ReadFile(path + ".tree")
	if errors.Is(err, os.ErrNotExist) {
		source, err := os.ReadFile(path + ".jsonl")
		if err != nil {
			return nil, err
		}
		return parseTree(source)
	}
	if err != nil {
		return nil, err
	}
	var t tree
	if json.Unmarshal(raw, &t) != nil || len(t) == 0 {
		return nil, errNode
	}
	for i, n := range t {
		if n.Deleted && i > 0 {
			continue
		}
		if i > 0 && !n.System {
			t[i].bindPortable(false)
		}
		if n.Deleted || n.Row == nil || n.Parent < 0 || i > 0 && (n.Parent >= i || t[n.Parent].Deleted) ||
			n.Next != 0 && (n.Next <= i || n.Next >= len(t) || t[n.Next].Deleted || t[n.Next].Parent != i) {
			return nil, errNode
		}
	}
	// Earlier Go trees retained ST terminal variables in the header.
	leaf := 0
	for t[leaf].Next != 0 {
		leaf = t[leaf].Next
	}
	return t, t.bindHeaderVars(leaf)
}

func (l *Library) Change(cardID, id string, target int, op, text string) (Chat, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, path, err := l.editTree(cardID, id, target)
	if err != nil {
		return Chat{}, err
	}
	if op != "select" && op != "name" && !t[target].visible() {
		return Chat{}, errNode
	}
	n := &t[target]
	var before, after macroVars
	var applied regexSet
	switch op {
	case "name":
		if err = n.rename(text); err != nil {
			return Chat{}, err
		}
	case "edit", "branch":
		// Editing a past row uses its terminal's saved variables without
		// selecting that branch. A new sibling starts at its shared parent.
		view := slices.Clone(t)
		leaf := target
		if op == "branch" {
			leaf = n.Parent
			view[leaf].Next = 0
		} else {
			for t[leaf].Next != 0 {
				leaf = t[leaf].Next
			}
		}
		for i := leaf; i != 0; i = view[i].Parent {
			view[view[i].Parent].Next = i
		}
		actor := cardID
		if t[0].Group != nil && n.SpeakerID != "" {
			actor = n.SpeakerID
		}
		m, globals, err := l.chatMacros(actor, id, t, leaf)
		if actor != cardID && errors.Is(err, os.ErrNotExist) {
			m, globals, err = l.chatMacros(cardID, id, t, leaf)
		}
		if err != nil {
			return Chat{}, err
		}
		m.history(view, view.chat(id))
		call := regexCall{placement: n.placement(), edit: true}
		if call.placement != regexNarrator {
			call.speaker = n.text("name")
		}
		text = m.expand(m.applyRegex(text, call))
		applied = m.regex
		before, after = globals, m.global
		if op == "branch" {
			target = t.append(n.Parent, messageRow(n.text("name"), text, n.role() == "user"))
			t[target].SpeakerID = n.SpeakerID
			t[target].Narrator = call.placement == regexNarrator
			leaf = target
		} else {
			t.forgetSource(target)
			n.RollTurns = nil
			n.Row["mes"] = encoded(text)
			n.Swipe = text
		}
		if err = t[leaf].putMacroState(m.snapshot()); err != nil {
			return Chat{}, err
		}
	case "select":
	default:
		return Chat{}, errors.New("tavern/invalid-action")
	}
	if op == "branch" || op == "select" {
		for i := target; i != 0; i = t[i].Parent {
			t[t[i].Parent].Next = i
		}
	}
	if op != "branch" {
		t[0].Revision++
	}
	if err = l.saveTurn(path+".tree", encoded(t), before, after); err != nil {
		return Chat{}, err
	}
	return l.storedChat(path, cardID, id, t, applied)
}
