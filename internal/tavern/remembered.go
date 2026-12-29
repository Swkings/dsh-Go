package tavern

import (
	"slices"
	"strconv"
	"strings"
)

// Regeneration can use a different parent from the last selected reply.
func (t tree) factsAt(leaf int, at int64) []directorMemory {
	m := t[0].Memories
	if m == nil || len(m.Facts) == 0 {
		return nil
	}
	branch := map[int]bool{}
	for i := leaf; i != 0; i = t[i].Parent {
		branch[i] = true
	}
	var facts []directorMemory
	for _, r := range m.Facts {
		if branch[r.Source] && r.active(at) {
			facts = append(facts, r)
		}
	}
	return facts
}

func (t tree) memoryCount(at int64) int {
	return t[0].Memories.count(at) + len(t.factsAt(t.leaf(), at))
}

// Unlike the legacy Memory book, remembered facts can match even when
// the director has no plan. The local chat grant still applies to both.
func (t tree) withRemembered(books []worldBook, leaf int, at int64) []worldBook {
	m := t[0].Memories
	if m == nil || !m.Enabled {
		return books
	}
	facts := t.factsAt(leaf, at)
	if len(facts) == 0 || t.protectedBranch(leaf) {
		return books
	}
	used := make(map[string]bool, len(books))
	for _, b := range books {
		used[b.id] = true
	}
	base := "dshgo:remember:" + strings.TrimPrefix(m.BookID, "dshgo:memory:")
	id := base
	for n := 1; used[id]; n++ {
		id = base + ":" + strconv.Itoa(n)
	}
	return addMemoryBook(books, "Remembered facts", id, facts, at)
}

// Dart invalidates a body on any write and increments the source epoch
// on soft deletion. Undo restores messages, never those facts.
func (t tree) forgetSource(changed int) {
	invalid := func(source int) bool {
		return source == changed || source <= 0 || source >= len(t) || t[source].Deleted
	}
	collection := t[0].Remember
	if collection != nil {
		collection.Pending = slices.DeleteFunc(collection.Pending, func(p RememberProposal) bool { return invalid(p.Source) })
	}
	m := t[0].Memories
	if m == nil {
		return
	}
	n := len(m.Facts)
	m.Facts = slices.DeleteFunc(m.Facts, func(r directorMemory) bool {
		if !invalid(r.Source) {
			return false
		}
		if collection != nil {
			delete(collection.Local, r.ID)
		}
		return true
	})
	if len(m.Facts) != n && m.Enabled {
		m.Revision++
	}
}
