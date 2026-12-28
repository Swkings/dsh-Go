package desktop

type SessionSeen struct {
	Scope    string           `json:"scope"`
	Baseline *int64           `json:"baseline"`
	Seen     map[string]int64 `json:"seen"`
}

type savedSessionSeen struct {
	Baseline *int64           `json:"baseline"`
	Seen     map[string]int64 `json:"seen"`
}

func (s *Service) LoadSessionSeen() (SessionSeen, error) {
	target := s.draftTarget()
	page := SessionSeen{Scope: target.key, Seen: make(map[string]int64)}
	if target.key == "" {
		return page, nil
	}
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	record, err := s.drafts.read()
	if err != nil {
		return SessionSeen{}, err
	}
	if target != s.draftTarget() {
		return SessionSeen{}, errDisconnected
	}
	saved := record.Seen[target.owner]
	page.Baseline = saved.Baseline
	if saved.Seen != nil {
		page.Seen = saved.Seen
	}
	return page, nil
}

// The caller serializes complete snapshots. Omitted session IDs are forgotten.
func (s *Service) SaveSessionSeen(update SessionSeen) error {
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	target := s.draftTarget()
	if update.Scope == "" || update.Scope != target.key {
		return errDisconnected
	}
	record, err := s.drafts.read()
	if err != nil {
		return err
	}
	if target != s.draftTarget() {
		return errDisconnected
	}
	if record.Seen == nil {
		record.Seen = make(map[string]savedSessionSeen)
	}
	record.Seen[target.owner] = savedSessionSeen{Baseline: update.Baseline, Seen: update.Seen}
	return s.drafts.write(record)
}
