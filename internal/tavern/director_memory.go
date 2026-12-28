package tavern

import (
	"encoding/json"
	"errors"
	"time"
)

// Only node zero of a private tree can hold memory or the user's grant.
// Neither portable chat metadata nor the automatic director switch owns it.
type directorMemories struct {
	BookID   string
	Rows     []directorMemory
	Enabled  bool
	Revision uint64
}

type directorMemory struct {
	ID        string
	Entry     json.RawMessage
	ExpiresAt int64
}

func (r directorMemory) active(at int64) bool {
	return r.ExpiresAt == 0 || r.ExpiresAt > at
}

func (m *directorMemories) count(at int64) int {
	n := 0
	for _, row := range m.Rows {
		if row.active(at) {
			n++
		}
	}
	return n
}

var errDirectorMemoryUnavailable = errors.New("tavern/director-memory-unavailable")

func (l *Library) SetDirectorMemory(cardID, id string, enabled bool) (DirectorState, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy[id] {
		return DirectorState{}, errShelfBusy
	}
	path, err := l.path(cardID, id)
	if err != nil {
		return DirectorState{}, err
	}
	t, err := readTree(path)
	if err != nil {
		return DirectorState{}, err
	}
	m := t[0].Memories
	if enabled {
		if m == nil || m.count(time.Now().UnixMilli()) == 0 {
			return DirectorState{}, errDirectorMemoryUnavailable
		}
		if _, _, err := l.directorSource(path, t, t.leaf()); err != nil {
			return DirectorState{}, err
		}
	}
	if m != nil && m.Enabled != enabled {
		m.Enabled = enabled
		m.Revision++
		if save(path+".tree", encoded(t)) != nil {
			return DirectorState{}, errShelfStorage
		}
		l.stopDirector(path)
	}
	return l.directorState(path, t)
}
