package social

import (
	"errors"
	"slices"
	"time"
)

type daily struct {
	Last  int64
	Count int
}

func (d daily) today(now time.Time) int {
	last := time.UnixMilli(d.Last).In(now.Location())
	if last.YearDay() != now.YearDay() || last.Year() != now.Year() {
		return 0
	}
	return d.Count
}

func (d *daily) add(now time.Time) {
	d.Count = d.today(now) + 1
	d.Last = now.UnixMilli()
}

func (d daily) full(cap *int, now time.Time) bool { return cap != nil && d.today(now) >= *cap }

type line struct {
	Speaker string `json:"speaker"`
	Text    string `json:"text"`
}

type visit struct {
	ID, Role, Phase                 string
	Guest, Host                     SignedCard
	Started, Deadline, Finished     int64
	Transcript                      []line
	RealCount                       int
	Gift, Note, GuestGift, HostGift string
}

type postcard struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Guest      Card   `json:"guest"`
	Host       Card   `json:"host"`
	At         int64  `json:"at"`
	Report     string `json:"report"`
	GuestGift  string `json:"guestGift"`
	HostGift   string `json:"hostGift"`
	Transcript []line `json:"transcript"`
	Read       bool   `json:"read"`
	Kept       bool   `json:"kept"`
}

func (v *visit) peer() SignedCard {
	if v.Role == "guest" {
		return v.Host
	}
	return v.Guest
}

func (v *visit) own() SignedCard {
	if v.Role == "guest" {
		return v.Guest
	}
	return v.Host
}

func speaker(i int) string { return [2]string{"guest", "host"}[i%2] }

func (v *visit) ready(s *session) bool {
	if v.Role == "host" && (s.Hidden || !s.ReceiveGuests) {
		return false
	}
	return v.Phase != "active" || s.now() < v.Deadline && len(v.Transcript) < 4 && speaker(len(v.Transcript)) == v.Role
}

func (v *visit) ending(report any) map[string]any {
	return map[string]any{
		"id": v.ID, "at": v.Finished, "realCount": v.RealCount, "guestGift": v.GuestGift,
		"hostGift": v.HostGift, "transcript": v.Transcript, "reportForHostOwner": report,
	}
}

// The closing frame must fit even for multi-codepoint grapheme clusters.
func (v visit) fits() bool {
	const latest = 8640000000000000
	v.Finished = latest
	v.Transcript = slices.Clone(v.Transcript)
	for len(v.Transcript) < 4 {
		v.Transcript = append(v.Transcript, line{speaker(len(v.Transcript)), "…"})
	}
	if v.HostGift == "" {
		v.HostGift = "…"
	}
	if v.GuestGift == "" && v.Gift != "none" {
		v.GuestGift = "…"
	}
	var report any
	if v.RealCount != 4 {
		report = "…"
	}
	return MailBytes(v.Guest, "visit_end", latest, v.ending(report)) <= MaxMailBytes
}

func (s *session) dropVisitMail(key string) {
	s.Outbox = slices.DeleteFunc(s.Outbox, func(m outgoing) bool { return m.Visit == key })
}

func (s *session) cancelVisit(key string) {
	v := s.Visits[key]
	n := s.Neighbors[v.peer().Card.FishID]
	used := &n.Trips
	if v.Role == "host" {
		used = &n.Received
	}
	// Cancellation returns the per-peer slot, not the host's daily workload.
	if used.today(time.UnixMilli(v.Deadline-day).In(s.porch.now().Location())) > 0 {
		used.Count--
	}
	s.removeVisit(key)
}

func (s *session) removeVisit(key string) {
	s.dropVisitMail(key)
	delete(s.Visits, key)
	s.Receipts[key] = true
}

func (s *session) outing() bool {
	for _, v := range s.Visits {
		if v.Role == "guest" {
			return true
		}
	}
	return s.porch.departing
}

func (s *session) startVisit(in input) error {
	n := s.Neighbors[in.FishID]
	if n == nil || s.Card == nil || s.Hidden {
		return errGone
	}
	if s.outing() {
		return errors.New("social/outingUnderway")
	}
	now := s.porch.now()
	if n.Trips.full(s.PerNeighborDailyCap, now) {
		return errors.New("social/dailyCapReached")
	}
	switch in.Gift {
	case "none", "tea", "pebble", "bookmark", "shell":
	default:
		return errInvalid
	}
	if err := RequirePublicText(in.Note); err != nil {
		return err
	}
	if !visitField(in.Note, 40, true) {
		return errVisit
	}
	// The opening isn't durable until the model replies. Hold this slot
	// while generation (or an automatic lookup) releases the porch mutex.
	s.porch.departing = true
	defer func() { s.porch.departing = false }()
	card, err := lookup(s, func() (*SignedCard, error) { return s.porch.Client.GetCard(s.ctx, in.FishID) })
	if err != nil {
		return err
	}
	phase := "active"
	if card == nil {
		if s.automatic {
			return errGone
		}
		phase = "fallback"
	} else if !matches(n.Peer, *card) {
		return errGone
	} else if card.UpdatedAtMs > n.Peer.UpdatedAtMs {
		// The review dialog showed the cached public card.
		s.pair(*card, now.UnixMilli())
		if err := s.save(); err != nil {
			return err
		}
		return errStale
	}
	if s.automatic && card.Canonical != n.Peer.Canonical {
		return errStale
	}
	// A lookup that crosses midnight must reserve the actual admission day.
	now = s.porch.now()
	if n.Trips.full(s.PerNeighborDailyCap, now) {
		return errors.New("social/dailyCapReached")
	}
	v := &visit{
		ID: RandomID(), Role: "guest", Phase: phase, Guest: *s.Card, Host: n.Peer,
		Started: now.UnixMilli(), Deadline: now.UnixMilli() + day, Gift: in.Gift, Note: in.Note,
		Transcript: []line{},
	}
	if !v.fits() {
		return errSize
	}
	s.Visits[v.ID] = v
	n.Trips.add(now)
	if phase == "fallback" {
		return s.save()
	}
	in.ID = v.ID
	return s.resumeVisit(in)
}

func (s *session) resumeVisit(in input) error {
	v := s.Visits[in.ID]
	if v == nil || !v.ready(s) {
		return errStale
	}
	switch v.Phase {
	case "closed":
		report, other, err := s.summarize(in, v)
		if err != nil {
			return err
		}
		if v.Role == "guest" {
			body := v.ending(other)
			if err := s.enqueue(v.Guest, v.Host, "visit_end", body, "", ""); err != nil {
				return err
			}
			if v.RealCount < 4 {
				delete(body, "realCount")
				if err := s.enqueue(v.Guest, v.Host, "postcard", body, "", ""); err != nil {
					return err
				}
			}
		}
		s.finish(in.ID, v, report)
	case "fallback":
		if err := s.fill(in, v); err != nil {
			return err
		}
		v.Phase = "closed"
		v.Finished = s.now()
		if !v.fits() {
			return errSize
		}
	default:
		turn := len(v.Transcript)
		text, gift, err := s.reply(in, v)
		if err != nil {
			return err
		}
		if v.Role == "guest" && s.now() >= v.Deadline {
			return errStale
		}
		kind := "visit_reply"
		body := map[string]any{"id": v.ID, "turn": turn, "text": text, "giftName": nil}
		switch turn {
		case 0:
			kind = "visit_open"
			v.GuestGift = gift
			body = map[string]any{
				"id": v.ID, "text": text, "gift": v.Gift, "guestGift": gift, "startedAt": v.Started,
				"hostStamp": v.Host.UpdatedAtMs, "note": nil,
			}
			if v.Note != "" {
				body["note"] = v.Note
			}
		case 1:
			v.HostGift = gift
			body["giftName"] = gift
		}
		v.Transcript = append(v.Transcript, line{v.Role, text})
		// A host reply stays tentative until the guest confirms it.
		if v.Role == "guest" {
			v.RealCount = len(v.Transcript)
		}
		if !v.fits() {
			return errSize
		}
		if err := s.enqueue(v.own(), v.peer(), kind, body, "", in.ID); err != nil {
			return err
		}
	}
	if err := s.save(); err != nil {
		return err
	}
	return s.drain()
}

func (s *session) finish(key string, v *visit, report string) {
	kind := "sent"
	if v.Role == "host" {
		kind = "received"
	} else {
		// Per-neighbor ordering and quota use admission. The schedule starts
		// at completion, which may be a different local date.
		n := s.Neighbors[v.Host.Card.FishID]
		n.LastVisitAt = max(n.LastVisitAt, v.Started)
		s.VisitClock = v.Finished
	}
	s.removeVisit(key)
	s.drop(v.peer().Card.FishID, "decline."+key)
	c := postcard{
		ID: key, Kind: kind, Guest: publicCard(v.Guest.Card), Host: publicCard(v.Host.Card),
		At: v.Finished, Report: publicText(report), GuestGift: publicText(v.GuestGift),
		HostGift: publicText(v.HostGift), Transcript: v.Transcript,
	}
	for i := range c.Transcript {
		c.Transcript[i].Text = publicText(c.Transcript[i].Text)
	}
	s.Postcards = append([]postcard{c}, s.Postcards...)
	recent := 0
	s.Postcards = slices.DeleteFunc(s.Postcards, func(p postcard) bool {
		if p.Kept {
			return false
		}
		recent++
		return recent > 100
	})
}
