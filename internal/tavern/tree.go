package tavern

import (
	"errors"
	"strings"
	"time"
)

type TreeNode struct {
	Node         int    `json:"node"`
	Parent       int    `json:"parent"`
	Role         string `json:"role"`
	Speaker      string `json:"speaker"`
	SpeakerID    string `json:"speakerId"`
	Preview      string `json:"preview"`
	At           string `json:"at"`
	Current      bool   `json:"current"`
	Hidden       bool   `json:"hidden"`
	SiblingIndex int    `json:"siblingIndex"`
	SiblingCount int    `json:"siblingCount"`
	Label        string `json:"label"`
}

func (n node) treeRole() string {
	switch {
	case n.System:
		return "system"
	case n.role() == "user":
		return "user"
	case n.isNarrator():
		return "narrator"
	default:
		return "character"
	}
}

func treePreview(text string) string {
	remaining := 64
	for i := range text {
		if remaining == 0 {
			return strings.Clone(text[:i])
		}
		remaining--
	}
	return text
}

// Only saved rows belong in the tree. Reading during generation must not
// trigger display regexes, expand macros or take the active turn's busy slot.
func (l *Library) Tree(cardID, id string) ([]TreeNode, error) {
	path, err := l.path(cardID, id)
	if err != nil {
		return nil, err
	}
	t, err := readTree(path)
	if err != nil {
		return nil, err
	}
	current := make([]bool, len(t))
	for i := t[0].Next; i != 0; i = t[i].Next {
		current[i] = true
	}
	out := make([]TreeNode, 0, len(t)-1)
	counts := make([]int, len(t))
	for i := 1; i < len(t); i++ {
		n := t[i]
		if n.Deleted {
			continue
		}
		at := n.text("send_date")
		if at == "" {
			if stamp := messageTime(n); !stamp.IsZero() {
				at = stamp.UTC().Format(time.RFC3339Nano)
			}
		}
		out = append(out, TreeNode{
			Node: i, Parent: n.Parent, Role: n.treeRole(), Speaker: n.text("name"), SpeakerID: n.SpeakerID,
			Preview: treePreview(n.text("mes")), At: at, Current: current[i], Hidden: n.hidden(),
			SiblingIndex: counts[n.Parent], Label: n.label(),
		})
		counts[n.Parent]++
	}
	for i := range out {
		out[i].SiblingCount = counts[out[i].Parent]
	}
	return out, nil
}

func (l *Library) SetHidden(cardID, id string, target int, hidden bool) (Chat, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, path, err := l.editTree(cardID, id, target)
	if err != nil {
		return Chat{}, err
	}
	t[target].Row["is_system"] = encoded(hidden)
	chat, err := l.saveTreeEdit(cardID, id, path, t)
	if err == nil {
		chat.UndoToken = l.pendingDeletion(path, t)
	}
	return chat, err
}

func (l *Library) editTree(cardID, id string, target int) (tree, string, error) {
	if l.busy[id] {
		return nil, "", errors.New("tavern/chat-busy")
	}
	path, err := l.path(cardID, id)
	if err != nil {
		return nil, "", err
	}
	t, err := readTree(path)
	if err != nil {
		return nil, "", err
	}
	if target < 1 || target >= len(t) || t[target].Deleted {
		return nil, "", errNode
	}
	return t, path, nil
}

// Finish projection before the atomic replacement. A failed mutation must
// neither discard the caller's undo nor hide a successful deletion.
func (l *Library) saveTreeEdit(cardID, id, path string, t tree) (Chat, error) {
	t[0].Revision++
	chat, err := l.displayChat(cardID, id, t, nil)
	if err != nil {
		return Chat{}, err
	}
	if err = save(path+".tree", encoded(t)); err != nil {
		return Chat{}, err
	}
	return chat, nil
}
