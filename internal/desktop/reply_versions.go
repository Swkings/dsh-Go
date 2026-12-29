package desktop

import "slices"

type ReplyFork struct {
	ParentSessionID string `json:"parentSessionId"`
	ParentPromptSeq int64  `json:"parentPromptSeq"`
	ChildSessionID  string `json:"childSessionId"`
	ChildPromptSeq  *int64 `json:"childPromptSeq,omitempty"`
	Edited          bool   `json:"edited"`
}

type ReplyIndex struct {
	Forks   []ReplyFork `json:"forks"`
	Recent  []string    `json:"recent"`
	Unsaved bool        `json:"unsaved,omitempty"`
}

// One lifetime per connection, including unremembered pairs. Only explicit
// prompt edits and regenerations are indexed. Keep links through deleted
// authors: a surviving descendant can still contain their exact replies.
type replySession struct {
	owner, connection   string
	index               ReplyIndex
	preview             *legacyReplyPlan
	known               map[string]bool
	readFailed, unsaved bool
}

func (v *replySession) add(f ReplyFork) bool {
	if f.ParentSessionID == "" || f.ChildSessionID == "" || f.ParentSessionID == f.ChildSessionID ||
		v.known[f.ChildSessionID] || f.ParentPromptSeq < 0 || f.ChildPromptSeq != nil && *f.ChildPromptSeq < 0 {
		return false
	}
	v.known[f.ParentSessionID], v.known[f.ChildSessionID] = true, true
	v.index.Forks = append(v.index.Forks, f)
	return true
}

func (v *replySession) restore(saved ReplyIndex) {
	v.known = make(map[string]bool)
	v.index = ReplyIndex{Forks: []ReplyFork{}, Recent: []string{}}
	for _, f := range saved.Forks {
		v.add(f)
	}
	for _, id := range saved.Recent {
		if v.known[id] {
			v.index.Recent = append(v.index.Recent, id)
		}
	}
}

func (v *replySession) selectSession(id string, seq *int64) bool {
	if !v.known[id] {
		return false
	}
	changed := false
	if seq != nil {
		for i, f := range v.index.Forks {
			if f.ChildSessionID == id && f.ChildPromptSeq == nil {
				v.index.Forks[i].ChildPromptSeq = seq
				changed = true
				break
			}
		}
	}
	recent := v.index.Recent
	if len(recent) == 0 || recent[len(recent)-1] != id {
		v.index.Recent = append(slices.DeleteFunc(recent, func(s string) bool { return s == id }), id)
		changed = true
	}
	return changed
}

func (s *Service) replySession() *replySession {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.activeLocked(); err != nil {
		return nil
	}
	return s.versions
}

func (s *Service) ReplyVersions(connection string) (ReplyIndex, error) {
	v := s.replySession()
	if v == nil || v.connection != connection {
		return ReplyIndex{}, errDisconnected
	}
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	if _, err := s.updateReplies(v, nil); err != nil {
		return ReplyIndex{}, err
	}
	return ReplyIndex{Forks: slices.Clone(v.index.Forks), Recent: slices.Clone(v.index.Recent), Unsaved: v.unsaved}, nil
}

func (s *Service) observeReply(st *stream, seq *int64) {
	s.mu.Lock()
	if s.streams["chat"] != st || st.chat == nil {
		s.mu.Unlock()
		return
	}
	st.chat.ownPrompt = seq
	v := s.versions
	s.mu.Unlock()
	s.recordReply(v, nil)
}

func (s *Service) recordReply(v *replySession, fork *ReplyFork) {
	if v == nil {
		return
	}
	s.drafts.mu.Lock()
	var changed bool
	// A normal Watch never unlocks the keychain. A later first read will see
	// the selected snapshot and any receipt already delivered for that scope.
	if v.known != nil || fork != nil {
		changed, _ = s.updateReplies(v, fork)
	}
	s.drafts.mu.Unlock()
	if changed && s.emit != nil {
		s.emit("reply-versions", map[string]string{"connection": v.connection})
	}
}

// The draft lock serializes read-modify-write with text edits, even across
// reconnects. Never hold the Service lock while waiting for platform storage.
func (s *Service) updateReplies(v *replySession, fork *ReplyFork) (bool, error) {
	if v != s.replySession() {
		return false, errDisconnected
	}
	initial := v.known == nil
	var record draftArchive
	var err error
	if initial {
		if v.owner != "" {
			record, err = s.drafts.read()
			if err != nil && fork == nil {
				return false, err
			}
			v.readFailed = err != nil
		}
		v.restore(record.Replies[v.owner])
	}
	s.mu.Lock()
	if s.versions != v {
		s.mu.Unlock()
		return false, errDisconnected
	}
	st := s.streams["chat"]
	var id string
	var seq *int64
	if st != nil && st.chat != nil && st.chat.ctx.Err() == nil {
		id, seq = st.chat.id, st.chat.ownPrompt
	}
	s.mu.Unlock()
	changed := fork != nil && v.add(*fork)
	changed = v.selectSession(id, seq) || changed
	if changed && v.owner != "" && !v.readFailed {
		if !initial {
			record, err = s.drafts.read()
		}
		if err == nil && s.replySession() == v {
			if record.Replies == nil {
				record.Replies = make(map[string]ReplyIndex)
			}
			record.Replies[v.owner] = v.index
			err = s.drafts.write(record)
		}
	}
	// A local write error cannot undo the Host's fork. Retain the in-memory
	// relationship but never overwrite an index we could not decrypt.
	if changed {
		v.unsaved = v.readFailed || err != nil
	}
	if s.replySession() != v {
		return false, errDisconnected
	}
	return changed, nil
}
