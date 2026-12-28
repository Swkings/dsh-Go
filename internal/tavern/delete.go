package tavern

import (
	"crypto/rand"
	"errors"
	"maps"
)

type Deletion struct {
	Chat  Chat   `json:"chat"`
	Token string `json:"token"`
}

var errDeletionUnavailable = errors.New("tavern/deletion-unavailable")

// Only the removed rows stay in the open library. On disk, empty slots reserve
// their IDs so a stale action can never address a subsequently appended row.
type deletedBranch struct {
	path     string
	root     int
	selected bool
	revision uint64
	nodes    map[int]node
}

func (child *node) promote(parent node, state fields) error {
	// A promoted child must retain inherited state even if it is restored later.
	child.ProtectedState = child.ProtectedState || parent.protected(parent.macroState())
	if !child.FullState {
		inherited := maps.Clone(state)
		for key := range child.macroState() {
			delete(inherited, key)
		}
		if len(inherited) > 0 {
			child.Row = maps.Clone(child.Row)
			if err := child.putMacroState(inherited); err != nil {
				return err
			}
		}
		child.FullState = true
	}

	child.Parent = parent.Parent
	// A missing world checkpoint inherits from the old parent. Local macro
	// snapshots live on each child already and must not be re-evaluated.
	if child.World == nil {
		child.World = parent.World
	}
	return nil
}

func (l *Library) DeleteMessage(cardID, id string, target int) (Chat, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, path, err := l.editTree(cardID, id, target)
	if err != nil {
		return Chat{}, err
	}
	t.splitSwipeVars()
	n := t[target]
	state := t.storyState(target)
	for i := target + 1; i < len(t); i++ {
		if t[i].Parent == target {
			if err := t[i].promote(n, state); err != nil {
				return Chat{}, err
			}
		}
	}
	if t[n.Parent].Next == target {
		t[n.Parent].Next = n.Next
	}
	// Prepare pending promotions on copies. A failed save must leave undo intact.
	pending := map[string]node{}
	for token, batch := range l.deletions {
		if batch.path != path {
			continue
		}
		root := batch.nodes[batch.root]
		if root.Parent == target {
			if err := root.promote(n, state); err != nil {
				return Chat{}, err
			}
			pending[token] = root
		}
	}
	t[target] = node{Deleted: true}
	t.forgetSource(target)
	chat, err := l.saveTreeEdit(cardID, id, path, t)
	if err != nil {
		return Chat{}, err
	}
	for token, root := range pending {
		batch := l.deletions[token]
		batch.nodes[batch.root] = root
	}
	return chat, nil
}

func (t tree) replacement(target int) int {
	previous := 0
	for i := 1; i < len(t); i++ {
		if i == target || t[i].Deleted || t[i].Parent != t[target].Parent {
			continue
		}
		if i > target {
			return i
		}
		previous = i
	}
	return previous
}

func (l *Library) DeleteFrom(cardID, id string, target int) (Deletion, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, path, err := l.editTree(cardID, id, target)
	if err != nil {
		return Deletion{}, err
	}
	t.splitSwipeVars()
	parent := t[target].Parent
	batch := deletedBranch{path: path, root: target, selected: t[parent].Next == target, nodes: map[int]node{}}
	if batch.selected {
		t[parent].Next = t.replacement(target)
	}
	// Parents always precede children. Previously removed subtrees retain
	// their own tokens, including when this deletion takes their parent.
	for i := target; i < len(t); i++ {
		if _, child := batch.nodes[t[i].Parent]; i == target || child {
			batch.nodes[i] = t[i]
			t[i] = node{Deleted: true}
		}
	}
	t.forgetSource(target)
	chat, err := l.saveTreeEdit(cardID, id, path, t)
	if err != nil {
		return Deletion{}, err
	}
	batch.revision = t[0].Revision
	token := rand.Text()
	if l.deletions == nil {
		l.deletions = map[string]deletedBranch{}
	}
	l.deletions[token] = batch
	return Deletion{Chat: chat, Token: token}, nil
}

func (b deletedBranch) available(t tree) bool {
	parent := b.nodes[b.root].Parent
	return b.root < len(t) && t[b.root].Deleted && !t[parent].Deleted
}

func (l *Library) pendingDeletion(path string, t tree) string {
	var latest string
	var revision uint64
	for token, batch := range l.deletions {
		if batch.path == path && batch.revision > revision && batch.available(t) {
			latest, revision = token, batch.revision
		}
	}
	return latest
}

func (l *Library) UndoDeleteFrom(cardID, id, token string) (Chat, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	path, err := l.path(cardID, id)
	if err != nil {
		return Chat{}, err
	}
	batch, ok := l.deletions[token]
	if !ok || batch.path != path {
		return Chat{}, errDeletionUnavailable
	}
	if l.busy[id] {
		return Chat{}, errors.New("tavern/chat-busy")
	}
	t, err := readTree(path)
	if err != nil {
		return Chat{}, err
	}
	if !batch.available(t) {
		return Chat{}, errDeletionUnavailable
	}
	for i, n := range batch.nodes {
		if i >= len(t) || !t[i].Deleted {
			return Chat{}, errDeletionUnavailable
		}
		t[i] = n
	}
	// Selecting another branch and then returning to the same replacement
	// is a newer choice too. Never roll back the full chat or its settings.
	if batch.selected && batch.revision == t[0].Revision {
		t[batch.nodes[batch.root].Parent].Next = batch.root
	}
	chat, err := l.saveTreeEdit(cardID, id, path, t)
	if err != nil {
		return Chat{}, err
	}
	delete(l.deletions, token)
	chat.UndoToken = l.pendingDeletion(path, t)
	return chat, nil
}
