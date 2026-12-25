package social

import (
	"crypto/sha256"
	"errors"
	"slices"
	"time"
)

const (
	inviteLifetime = int64(30 * time.Minute / time.Millisecond)
	day            = int64(24 * time.Hour / time.Millisecond)
)

type preview struct {
	code Invite
	card SignedCard
}

type issued struct {
	Expires int64
	Guests  map[string]bool
}

type neighbor struct {
	Peer                          SignedCard
	PairedAt, Pinned, LastVisitAt int64
	Trips, Received               daily
}

type pending struct {
	Peer            SignedCard
	Digest, Refused string
	SentAt          int64
}

func digest(input string) string {
	sum := sha256.Sum256([]byte(input))
	return encode(sum[:])
}

func matches(left, right SignedCard) bool {
	return left.Card.FishID == right.Card.FishID && left.SigningKey == right.SigningKey && left.PublicKey == right.PublicKey
}

func (s *session) invite() error {
	code := NewInvite(s.self)
	now := s.now()
	for _, item := range s.Issued {
		if item.Expires <= now {
			item.Expires = 0
		}
	}
	expires := now + inviteLifetime
	key := digest(code.Token)
	s.Issued[key] = &issued{Expires: expires, Guests: make(map[string]bool)}
	if err := s.save(); err != nil {
		return err
	}
	if !s.porch.CopyInvite(code.Link()) {
		delete(s.Issued, key)
		if err := s.save(); err != nil {
			return err
		}
		return errClipboard
	}
	s.extra["expiresAt"] = expires
	return nil
}

func (s *session) previewInvite() error {
	s.porch.preview = nil
	text, ok := s.porch.ReadInvite()
	if !ok {
		return errClipboard
	}
	code, err := ParseInvite(text)
	if err != nil {
		return err
	}
	if code.FishID == s.self.FishID {
		return errors.New("social/ownInvite")
	}
	if s.Blocked[code.FishID] {
		return errGone
	}
	if s.Scanned[digest(code.FishID+"\n"+code.Token)] {
		return errors.New("social/inviteUsed")
	}
	card, err := s.porch.Client.GetCard(s.ctx, code.FishID)
	if err != nil {
		return err
	}
	if card == nil {
		return errGone
	}
	if code.PublicKey != card.PublicKey || code.SigningKey != card.SigningKey {
		return errInvite
	}
	if peer := s.Neighbors[code.FishID]; peer != nil && !matches(peer.Peer, *card) {
		return errInvite
	}
	s.porch.preview = &preview{code, *card}
	s.extra["preview"] = publicCard(card.Card)
	return nil
}

func (s *session) accept(id string) error {
	p := s.porch.preview
	if p == nil || id != p.code.FishID || s.Blocked[id] {
		return errStale
	}
	key := digest(id + "\n" + p.code.Token)
	if s.Scanned[key] {
		return errors.New("social/inviteUsed")
	}
	if n := s.Neighbors[id]; n != nil && !matches(n.Peer, p.card) {
		return errInvite
	}
	if row := s.Pending[id]; row == nil || row.Digest != key {
		s.dismiss(id)
		s.Pending[id] = &pending{Peer: p.card, Digest: key, SentAt: s.now()}
		if err := s.enqueue(*s.Card, p.card, "pair", map[string]any{"token": p.code.Token}, "pair", ""); err != nil {
			return err
		}
		if err := s.save(); err != nil {
			return err
		}
	}
	s.porch.preview = nil
	return s.drain()
}

func (s *session) dismiss(id string) {
	delete(s.Pending, id)
	s.drop(id, "pair")
}

func (s *session) expirePairs() bool {
	now := s.now()
	changed := false
	for id, row := range s.Pending {
		if row.Refused == "" && row.SentAt+day <= now {
			s.dismiss(id)
			changed = true
		}
	}
	return changed
}

func (s *session) pair(card SignedCard, at int64) {
	id := card.Card.FishID
	if n := s.Neighbors[id]; n == nil {
		s.Neighbors[id] = &neighbor{Peer: card, PairedAt: at}
	} else if matches(n.Peer, card) && card.UpdatedAtMs > n.Peer.UpdatedAtMs {
		n.Peer = card
	}
}

func (s *session) redeem(m Mail) error {
	token := m.Body["token"].(string)
	key := digest(token)
	id := m.From.Card.FishID
	// Keep the confirmation ahead of any later visits. Until it arrives
	// the scanner must discard even authenticated mail from this fish.
	for _, queued := range s.Outbox {
		if queued.To == id && queued.PairToken == token {
			return nil
		}
	}
	item := s.Issued[key]
	now := s.now()
	reason := ""
	n := s.Neighbors[id]
	switch {
	case n != nil && !matches(n.Peer, m.From):
		reason = "invalid"
	case item == nil:
		reason = "invalid"
	case item.Guests[id]: // Preserve a prior decision across expiry, without reinstating a removed neighbor.
	case item.Expires <= now:
		item.Expires = 0
		reason = "expired"
	case item.Expires > now+inviteLifetime:
		item.Expires = 0
		reason = "invalid"
	default:
		item.Guests[id] = true
		s.pair(m.From, now)
	}
	body := map[string]any{"token": token}
	kind := "pair_ok"
	if reason != "" {
		body["reason"] = reason
		kind = "pair_no"
	}
	return s.enqueue(*s.Card, m.From, kind, body, "reply."+key, "")
}

func (s *session) confirm(m Mail) error {
	id := m.From.Card.FishID
	row := s.Pending[id]
	if row == nil || row.Refused != "" || !matches(row.Peer, m.From) || row.Digest != digest(id+"\n"+m.Body["token"].(string)) {
		return nil
	}
	if m.Kind == "pair_no" {
		row.Refused = map[string]string{"expired": "inviteExpired", "invalid": "inviteInvalid", "used": "inviteUsed"}[m.Body["reason"].(string)]
		s.drop(id, "pair")
		return nil
	}
	s.Scanned[row.Digest] = true
	s.dismiss(id)
	if m.From.UpdatedAtMs > row.Peer.UpdatedAtMs {
		row.Peer = m.From
	}
	s.pair(row.Peer, row.SentAt)
	if !s.Hidden {
		return s.updateCard(row.Peer)
	}
	return nil
}

func (s *session) drop(id, key string) {
	s.Outbox = slices.DeleteFunc(s.Outbox, func(m outgoing) bool { return m.To == id && m.Replace == key })
}
