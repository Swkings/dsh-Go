package tavern

import (
	"crypto/rand"
	"errors"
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

func (l *Library) deletionTree(cardID, id string, target int) (tree, string, error) {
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
	t.splitSwipeVars()
	return t, path, nil
}

// Finish projection before the atomic replacement. A failed mutation must
// neither discard the caller's undo nor hide a successful deletion.
func (l *Library) saveDeletion(cardID, id, path string, t tree) (Chat, error) {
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

func (child *node) promote(parent node) {
	child.Parent = parent.Parent
	// A missing world checkpoint inherits from the old parent. Local macro
	// snapshots live on each child already and must not be re-evaluated.
	if child.World == nil {
		child.World = parent.World
	}
}

func (l *Library) DeleteMessage(cardID, id string, target int) (Chat, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, path, err := l.deletionTree(cardID, id, target)
	if err != nil {
		return Chat{}, err
	}
	n := t[target]
	for i := target + 1; i < len(t); i++ {
		if t[i].Parent == target {
			t[i].promote(n)
		}
	}
	if t[n.Parent].Next == target {
		t[n.Parent].Next = n.Next
	}
	t[target] = node{Deleted: true}
	chat, err := l.saveDeletion(cardID, id, path, t)
	if err != nil {
		return Chat{}, err
	}
	// A pending child must also rejoin the surviving parent on undo.
	for _, batch := range l.deletions {
		if batch.path != path {
			continue
		}
		root := batch.nodes[batch.root]
		if root.Parent == target {
			root.promote(n)
			batch.nodes[batch.root] = root
		}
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
	t, path, err := l.deletionTree(cardID, id, target)
	if err != nil {
		return Deletion{}, err
	}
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
	chat, err := l.saveDeletion(cardID, id, path, t)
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
	chat, err := l.saveDeletion(cardID, id, path, t)
	if err != nil {
		return Chat{}, err
	}
	delete(l.deletions, token)
	chat.UndoToken = l.pendingDeletion(path, t)
	return chat, nil
}
