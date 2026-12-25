package social

import "slices"

// Replace coalesces card refreshes and replies to the same invite. All other
// frames retain their original per-recipient order across delivery failures.
type outgoing struct {
	To, Replace, Visit string
	Frame              []byte
	PairToken          string `json:",omitempty"`
}

func (s *session) enqueue(from, to SignedCard, kind string, body map[string]any, replace, visit string) error {
	item := outgoing{To: to.Card.FishID, Replace: replace, Visit: visit}
	if kind == "pair_ok" {
		// A delayed confirmation must carry the most recently approved card.
		item.PairToken = body["token"].(string)
	} else {
		frame, err := SealMail(s.self, from, to, kind, s.now(), body)
		if err != nil {
			return err
		}
		item.Frame = frame
	}
	if replace != "" {
		s.drop(to.Card.FishID, replace)
	}
	s.Outbox = append(s.Outbox, item)
	return nil
}

func (s *session) updateCard(peer SignedCard) error {
	return s.enqueue(*s.Card, peer, "card", map[string]any{}, "card", "")
}

func (s *session) saveCard(next Card, proof map[string]any) error {
	stamp := s.now()
	if s.Card != nil {
		stamp = max(stamp, s.Card.UpdatedAtMs+1)
	}
	card, err := signCard(s.self, next, stamp, proof, s.porch.islands.issuer)
	if err != nil {
		return err
	}
	s.Card = &card
	s.porch.preview = nil
	if s.Hidden {
		return s.save()
	}
	s.HostingPending = true
	return s.savePublication()
}

func (s *session) savePublication() error {
	s.Outbox = slices.DeleteFunc(s.Outbox, func(m outgoing) bool { return m.Replace == "card" })
	if !s.Hidden {
		for _, n := range s.Neighbors {
			if err := s.updateCard(n.Peer); err != nil {
				return err
			}
		}
	}
	return s.save()
}

func (s *session) sendPublication() error {
	if err := s.host(); err != nil {
		return err
	}
	return s.drain()
}

func (s *session) issue(err error) {
	if err != nil && s.extra["issue"] == nil {
		s.extra["issue"] = err.Error()
	}
}

func (s *session) host() error {
	if !s.HostingPending {
		return nil
	}
	c := s.porch.Client
	var err error
	if s.Hidden {
		err = c.DeleteCard(s.ctx, s.self)
	} else {
		err = c.PutCard(s.ctx, s.self, *s.Card)
	}
	if err != nil {
		s.issue(err)
		return nil
	}
	s.HostingPending = false
	return s.save()
}

func (s *session) sync() error {
	if s.Card == nil {
		return nil
	}
	if err := s.host(); err != nil {
		return err
	}
	c := s.porch.Client
	if c.MailCoolingDown() {
		s.issue(errLimited)
	}
	started := s.now()
	frames, err := lookup(s, func() ([]Frame, error) { return c.FetchMail(s.ctx, s.self) })
	if err == errStale {
		return err
	}
	if err != nil {
		s.issue(err)
		return s.drain()
	}
	ids := make([]string, 0, len(frames))
	for _, frame := range frames {
		m, err := OpenMail(s.self, frame.Body)
		if err == nil {
			// While hidden, do not expose local-only edits in a signed pair reply.
			if s.Hidden && m.Kind == "pair" && !s.Blocked[m.From.Card.FishID] {
				continue
			}
			if err := s.receive(m, frame.At); err != nil {
				return err
			}
		}
		ids = append(ids, frame.ID)
	}
	// A reply delivered to the relay in time counts even if this device was
	// offline. Only expire guest visits after reading that mailbox page.
	expired := false
	for key, v := range s.Visits {
		if v.Role == "guest" && v.Phase == "active" && v.Deadline <= started {
			v.Phase = "fallback"
			s.dropVisitMail(key)
			expired = true
		}
	}
	if len(ids) > 0 || expired {
		if err := s.save(); err != nil {
			return err
		}
		s.issue(c.AckMail(s.ctx, s.self, ids))
	}
	return s.drain()
}

func (s *session) receive(m Mail, arrived int64) error {
	id := m.From.Card.FishID
	if id == s.self.FishID || s.Blocked[id] {
		return nil
	}
	switch m.Kind {
	case "pair":
		return s.redeem(m)
	case "pair_ok", "pair_no":
		return s.confirm(m)
	}
	n := s.Neighbors[id]
	if n == nil || !matches(n.Peer, m.From) {
		return nil
	}
	s.pair(m.From, s.now())
	if m.Kind == "card" {
		return nil
	}
	return s.receiveVisit(m, arrived)
}

func (s *session) paused(m outgoing) bool {
	if s.Hidden && (m.PairToken != "" || m.Replace == "pair") {
		return true
	}
	v := s.Visits[m.Visit]
	if v == nil {
		return false
	}
	if v.Role == "host" {
		return s.Hidden || !s.ReceiveGuests
	}
	return v.Phase == "active" && s.now() >= v.Deadline
}

func (s *session) drain() error {
	c := s.porch.Client
	failed := make(map[string]bool)
	pending := s.Outbox[:0]
	for _, m := range s.Outbox {
		if s.paused(m) {
			pending = append(pending, m)
			continue
		}
		if !failed[m.To] && !c.MailCoolingDown() {
			frame := m.Frame
			if m.PairToken != "" {
				n := s.Neighbors[m.To]
				if n == nil {
					continue
				}
				var err error
				frame, err = SealMail(s.self, *s.Card, n.Peer, "pair_ok", s.now(), map[string]any{"token": m.PairToken})
				if err != nil {
					return err
				}
			}
			if err := c.PostMail(s.ctx, m.To, frame); err == nil {
				continue
			} else {
				s.issue(err)
			}
			failed[m.To] = true
		}
		pending = append(pending, m)
	}
	if len(pending) == len(s.Outbox) {
		return nil
	}
	s.Outbox = pending
	return s.save()
}
