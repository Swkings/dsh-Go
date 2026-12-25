package social

import "slices"

func (s *session) receiveVisit(m Mail, arrived int64) error {
	b := m.Body
	id := b["id"].(string)
	sender := m.From.Card.FishID
	key := "received." + sender + "." + id
	turn, _ := b["turn"].(int64)
	if m.Kind == "visit_decline" || m.Kind == "visit_reply" && turn != 2 {
		key = id
	}
	if s.Receipts[key] {
		return nil
	}
	v := s.Visits[key]
	if m.Kind == "visit_open" {
		if v != nil || s.Hidden || s.Card.UpdatedAtMs != b["hostStamp"] {
			return nil
		}
		now := s.porch.now()
		n := s.Neighbors[sender]
		if !s.ReceiveGuests || s.Hosted.full(s.HostDailyCap, now) || n.Received.full(s.PerNeighborDailyCap, now) {
			// A declined opening may still be followed by a legacy postcard.
			return s.enqueue(*s.Card, m.From, "visit_decline", map[string]any{"id": id, "turn": 1}, "decline."+key, "")
		}
		note, _ := b["note"].(string)
		v = &visit{
			ID: id, Role: "host", Phase: "active", Host: *s.Card, Guest: m.From,
			Started: b["startedAt"].(int64), Deadline: now.UnixMilli() + day,
			Gift: b["gift"].(string), Note: note, GuestGift: b["guestGift"].(string),
			Transcript: []line{{"guest", b["text"].(string)}}, RealCount: 1,
		}
		if v.fits() {
			s.Visits[key] = v
			s.Hosted.add(now)
			n.Received.add(now)
		}
		return nil
	}
	if m.Kind == "postcard" && v == nil {
		v = &visit{
			ID: id, Role: "host", Guest: m.From, Host: *s.Card, GuestGift: b["guestGift"].(string),
			HostGift: b["hostGift"].(string), Transcript: readLines(b), Finished: s.now(),
		}
		s.finish(key, v, b["reportForHostOwner"].(string))
		return nil
	}
	if v == nil || v.Phase != "active" || !matches(v.peer(), m.From) {
		return nil
	}
	switch m.Kind {
	case "postcard":
		b["realCount"] = int64(v.RealCount)
		if !validVisit("visit_end", b) {
			return nil
		}
		fallthrough
	case "visit_end":
		s.closeVisit(key, v, b)
	case "visit_decline":
		if len(v.Transcript) == 1 {
			v.Phase = "fallback"
			s.dropVisitMail(key)
		}
	case "visit_reply":
		if len(v.Transcript) != int(turn) || v.Role == "guest" && arrived >= v.Deadline {
			return nil
		}
		next := *v
		next.Transcript = append(next.Transcript, line{speaker(int(turn)), b["text"].(string)})
		next.RealCount = len(next.Transcript)
		if turn == 1 {
			next.HostGift = b["giftName"].(string)
		}
		if turn == 3 {
			next.Phase = "closed"
			next.Finished = s.now()
		}
		if next.fits() {
			*v = next
			s.dropVisitMail(key)
		}
	}
	return nil
}

func readLines(body map[string]any) []line {
	rows := body["transcript"].([]any)
	lines := make([]line, len(rows))
	for i, row := range rows {
		l := row.(map[string]any)
		lines[i] = line{l["speaker"].(string), l["text"].(string)}
	}
	return lines
}

func (s *session) closeVisit(key string, v *visit, b map[string]any) {
	count := int(b["realCount"].(int64))
	limit := len(v.Transcript)
	// A guest can confirm the line following a tentative host reply, but
	// cannot claim another genuine host turn that was never sent.
	if limit == 2 {
		limit = 3
	}
	if count < v.RealCount || count > limit || b["guestGift"] != v.GuestGift {
		return
	}
	if count >= 2 && v.HostGift != b["hostGift"] {
		return
	}
	lines := readLines(b)
	protected := min(len(v.Transcript), count)
	if !slices.Equal(lines[:protected], v.Transcript[:protected]) {
		return
	}
	v.Phase = "closed"
	v.Transcript = lines
	v.RealCount = count
	v.Finished = s.now()
	v.HostGift = b["hostGift"].(string)
	s.dropVisitMail(key)
	if report, ok := b["reportForHostOwner"].(string); ok {
		s.finish(key, v, report)
	}
}
