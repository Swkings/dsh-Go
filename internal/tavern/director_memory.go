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
	Facts    []directorMemory `json:",omitempty"`
	Enabled  bool
	Revision uint64
}

type directorMemory struct {
	ID        string
	Entry     json.RawMessage
	ExpiresAt int64
	Source    int `json:",omitempty"`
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
	return addMemoryBook(books, "Memory", m.BookID, m.Rows, at)
}

func addMemoryBook(books []worldBook, name, bookID string, entries []directorMemory, at int64) []worldBook {
	keys := make([]string, 0, len(entries))
	rows := make(map[string]directorMemory, len(entries))
	for _, r := range entries {
		if r.active(at) {
			keys = append(keys, r.ID)
			rows[r.ID] = r
		}
	}
	orderWorldKeys(keys)
	book := worldBook{Name: name, id: bookID, stName: bookID, source: "memory", directorMemory: true}
	for _, id := range keys {
		if e, ok := rows[id].worldEntry(bookID); ok {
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
		if m == nil || t.memoryCount(time.Now().UnixMilli()) == 0 {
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
