package tavern

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

var (
	errRememberStale       = errors.New("tavern/remember-stale")
	errRememberUnavailable = errors.New("tavern/remember-unavailable")
)

// Bind the decision to this tree and selected path. A change in the separate
// memory reading grant also requires a fresh review before accepting a fact.
func (t tree) rememberRevision(card, id string) string {
	header := t[0]
	return fmt.Sprintf("%x", sha256.Sum256(encoded([]any{card, id, header.Revision, t.leaf(), header.Remember, header.Memories.revision()})))
}

func (l *Library) Remember(cardID, id string) (RememberPanel, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	path, err := l.path(cardID, id)
	if err != nil {
		return RememberPanel{}, err
	}
	t, err := readTree(path)
	if err != nil {
		return RememberPanel{}, err
	}
	out := RememberPanel{Enabled: t.rememberEnabled(), Revision: t.rememberRevision(cardID, id), Proposals: []RememberProposal{}, Facts: []RememberProposal{}}
	collection := t[0].Remember
	if collection == nil {
		return out, nil
	}
	current := t.rememberPath()
	for _, p := range collection.Pending {
		if current[p.Source] {
			out.Proposals = append(out.Proposals, p)
		}
	}
	if m := t[0].Memories; m != nil {
		for _, fact := range m.Facts {
			if !collection.Local[fact.ID] || !current[fact.Source] {
				continue
			}
			var entry struct {
				Content string
				Key     []string
			}
			if json.Unmarshal(fact.Entry, &entry) != nil {
				return RememberPanel{}, errShelfStorage
			}
			out.Facts = append(out.Facts, RememberProposal{ID: fact.ID, Source: fact.Source, Text: entry.Content, Keywords: entry.Key})
		}
	}
	return out, nil
}

func (l *Library) SetRemember(cardID, id string, enabled bool, expectedRevision string) error {
	return l.updateRemember(cardID, id, expectedRevision, func(t tree, c *rememberCollection) error {
		if enabled && t.protectedBranch(t.leaf()) {
			return errRememberUnavailable
		}
		c.Enabled = enabled
		if !enabled {
			c.Pending = nil
		}
		return nil
	})
}

func (l *Library) DecideRemember(cardID, id, proposalID, decision, expectedRevision string) error {
	return l.updateRemember(cardID, id, expectedRevision, func(t tree, c *rememberCollection) error {
		current := t.rememberPath()
		m := t[0].Memories
		if decision == "forget" {
			if m == nil || !c.Local[proposalID] {
				return errRememberUnavailable
			}
			index := slices.IndexFunc(m.Facts, func(f directorMemory) bool { return f.ID == proposalID && current[f.Source] })
			if index < 0 {
				return errRememberUnavailable
			}
			m.Facts = slices.Delete(m.Facts, index, index+1)
			delete(c.Local, proposalID)
			if m.Enabled {
				m.Revision++
			}
			return nil
		}
		if !c.Enabled || decision != "accept" && decision != "reject" {
			return errRememberUnavailable
		}
		index := slices.IndexFunc(c.Pending, func(p RememberProposal) bool { return p.ID == proposalID && current[p.Source] })
		if index < 0 {
			return errRememberUnavailable
		}
		p := c.Pending[index]
		c.Pending = slices.Delete(c.Pending, index, index+1)
		if decision == "reject" {
			return nil
		}
		if m == nil {
			m = &directorMemories{BookID: "dshgo:memory:" + id}
			t[0].Memories = m
		}
		if c.Local == nil {
			c.Local = map[string]bool{}
		}
		c.Local[p.ID] = true
		m.Facts = append(m.Facts, directorMemory{ID: p.ID, Source: p.Source, Entry: encoded(storyObject{"content": p.Text, "key": p.Keywords})})
		if m.Enabled {
			m.Revision++
		}
		return nil
	})
}

func (l *Library) updateRemember(cardID, id, expected string, apply func(tree, *rememberCollection) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy[id] {
		return errShelfBusy
	}
	path, err := l.path(cardID, id)
	if err != nil {
		return err
	}
	t, err := readTree(path)
	if err != nil {
		return err
	}
	if expected != t.rememberRevision(cardID, id) {
		return errRememberStale
	}
	before := t[0].Memories.revision()
	if t[0].Remember == nil {
		t[0].Remember = &rememberCollection{}
	}
	if err = apply(t, t[0].Remember); err != nil {
		return err
	}
	t[0].Remember.Revision++
	if save(path+".tree", encoded(t)) != nil {
		return errShelfStorage
	}
	if before != t[0].Memories.revision() {
		l.stopDirector(path)
	}
	return nil
}
