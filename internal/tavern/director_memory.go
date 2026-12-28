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

func (m *directorMemories) revision() uint64 {
	if m == nil {
		return 0
	}
	return m.Revision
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

// A memory book is a per-request view. It is never a file book or a
// permanent addition to the group's shared list of enabled lorebooks.
func (m *directorMemories) withBook(books []worldBook, at int64) []worldBook {
	if m == nil || !m.Enabled {
		return books
	}
	var rows worldObject
	for _, r := range m.Rows {
		if r.active(at) {
			rows.set(r.ID, r.Entry)
		}
	}
	orderWorldKeys(rows.keys)
	book := worldBook{Name: "Memory", id: m.BookID, stName: m.BookID, source: "memory", directorMemory: true}
	for _, id := range rows.keys {
		row := directorMemory{ID: id, Entry: rows.values[id]}
		if e, ok := row.worldEntry(m.BookID); ok {
			book.Entries = append(book.Entries, e)
		}
	}
	if len(book.Entries) == 0 {
		return books
	}
	return append(books, book)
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
