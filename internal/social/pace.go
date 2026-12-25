package social

import (
	"cmp"
	"crypto/rand"
	"math/big"
	"reflect"
	"slices"
	"time"
)

// A user may switch back to manual during an automatic mailbox or card
// lookup. A result for an older record may neither be acked nor sent on.
func lookup[T any](s *session, get func() (T, error)) (T, error) {
	if !s.automatic {
		return get()
	}
	p := s.porch
	revision := p.revision
	p.mu.Unlock()
	result, err := get()
	p.mu.Lock()
	if p.revision != revision || s.ctx.Err() != nil {
		return result, errStale
	}
	return result, err
}

func (s *session) autoSync(in input) error {
	s.automatic = true
	s.extra["autoVisited"] = false
	if s.Card != nil {
		card, err := verifyCard(s.Card.Canonical, s.porch.islands.issuer)
		if err != nil || card.Card.FishID != s.self.FishID || !reflect.DeepEqual(card, *s.Card) {
			return errCard
		}
		if err := card.Card.Validate(); err != nil {
			return err
		}
	}
	if err := s.sync(); err != nil {
		return err
	}
	if s.extra["issue"] != nil || s.Hidden || s.HostingPending || s.Card == nil || s.outing() {
		return nil
	}
	now := s.porch.now()
	if due, err := s.due(now); err != nil || !due {
		return err
	}
	for _, n := range s.candidates(now) {
		peer, err := verifyCard(n.Peer.Canonical, s.porch.islands.issuer)
		if err != nil || !reflect.DeepEqual(peer, n.Peer) {
			return errCard
		}
		gifts := [...]string{"tea", "pebble", "bookmark", "shell", "none"}
		index, err := rand.Int(rand.Reader, big.NewInt(int64(len(gifts))))
		if err != nil {
			return errVisit
		}
		// Do not inherit caller-supplied notes or a target from the form.
		err = s.startVisit(input{FishID: peer.Card.FishID, Gift: gifts[index.Int64()], Lang: in.Lang, Channel: in.Channel})
		if err == errGone {
			continue
		}
		s.extra["autoVisited"] = err == nil
		return err
	}
	return nil
}

func (s *session) due(now time.Time) (bool, error) {
	anchor := s.VisitClock
	if anchor == 0 {
		// Older Go records stored the last completion on each neighbor.
		for _, n := range s.Neighbors {
			anchor = max(anchor, n.LastVisitAt)
		}
		for _, card := range s.Postcards {
			if card.Kind == "sent" {
				anchor = max(anchor, card.At)
			}
		}
	}
	if anchor == 0 {
		return true, nil
	}
	if anchor > now.UnixMilli() {
		// Re-anchor once after clock rollback. Do not move the quota day.
		s.VisitClock = now.UnixMilli()
		return false, s.save()
	}
	date := func(t time.Time) time.Time {
		y, m, d := t.In(now.Location()).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	return !date(now).Before(date(time.UnixMilli(anchor)).AddDate(0, 0, s.VisitDays)), nil
}

func (s *session) candidates(now time.Time) []*neighbor {
	var peers []*neighbor
	for id, n := range s.Neighbors {
		if id != s.self.FishID && !s.Blocked[id] && id == n.Peer.Card.FishID && !n.Trips.full(s.PerNeighborDailyCap, now) {
			peers = append(peers, n)
		}
	}
	slices.SortFunc(peers, func(a, b *neighbor) int {
		return cmp.Or(cmp.Compare(a.LastVisitAt, b.LastVisitAt), cmp.Compare(a.PairedAt, b.PairedAt), cmp.Compare(a.Peer.Card.FishID, b.Peer.Card.FishID))
	})
	return peers
}
