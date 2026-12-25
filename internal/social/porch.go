package social

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/Swkings/dsh-Go/internal/tavern"
	"github.com/Swkings/dsh-Go/internal/vault"
)

var (
	errStorage   = errors.New("social/storage")
	errInvalid   = errors.New("social/invalid")
	errStale     = errors.New("social/stale")
	errClipboard = errors.New("social/clipboard")
)

type Porch struct {
	Store      vault.Store
	Client     *Client
	ReadInvite func() (string, bool)
	CopyInvite func(string) bool

	mu        sync.Mutex
	departing bool
	revision  uint64
	preview   *preview
	now       func() time.Time
	pulseDue  time.Time
	islands   islandClient
}

type record struct {
	Identity                                          json.RawMessage
	Card                                              *SignedCard
	Claimed                                           *claimedIsland `json:",omitempty"`
	Hidden, HostingPending, SharePulse, ReceiveGuests bool
	HostDailyCap, PerNeighborDailyCap                 *int
	VisitDays                                         int   `json:",omitempty"`
	VisitClock                                        int64 `json:",omitempty"`
	LastPulse                                         int64
	Issued                                            map[string]*issued
	Scanned, Blocked                                  map[string]bool
	Neighbors                                         map[string]*neighbor
	Pending                                           map[string]*pending
	Outbox                                            []outgoing
	Visits                                            map[string]*visit
	Receipts                                          map[string]bool
	Hosted                                            daily
	Postcards                                         []postcard
}

type session struct {
	*record
	porch     *Porch
	ctx       context.Context
	self      *Identity
	extra     map[string]any
	author    func(func(int64, string, string) error) error
	automatic bool
}

type input struct {
	Card                         Card
	FishID, ID, Gift, Note, Lang string
	AccountID, Login             string
	Consent                      bool
	Channel                      tavern.Channel
	On                           *bool
	Cap                          *int
	Days                         *int
}

func (p *Porch) open(ctx context.Context) (*session, error) {
	if p.Client == nil {
		p.Client = &Client{}
	}
	if p.now == nil {
		p.now = time.Now
	}
	if p.islands.issuer == "" {
		p.islands.issuer = islandPublicKey
	}
	data, err := p.Store.Read()
	if err != nil {
		return nil, errStorage
	}
	r := &record{
		ReceiveGuests: true, HostDailyCap: new(5), PerNeighborDailyCap: new(1),
		Issued: make(map[string]*issued), Scanned: make(map[string]bool), Blocked: make(map[string]bool),
		Neighbors: make(map[string]*neighbor), Pending: make(map[string]*pending),
		Visits: make(map[string]*visit), Receipts: make(map[string]bool),
	}
	s := &session{record: r, porch: p, ctx: ctx, extra: make(map[string]any)}
	if data == nil {
		return s, nil
	}
	if json.Unmarshal(data, r) != nil {
		return nil, errStorage
	}
	s.self, err = ParseIdentity(r.Identity)
	if err != nil {
		return nil, err
	}
	if r.Card != nil && (r.Card.SigningKey != s.self.SigningKey || r.Card.PublicKey != s.self.PublicKey) {
		return nil, errIdentity
	}
	return s, nil
}

// Each command starts from the last durable record. Failed writes never
// become visible on the next read, nor authorize a mailbox acknowledgement.
func (s *session) save() error {
	data, err := json.Marshal(s.record)
	if err != nil || s.porch.Store.Write(data) != nil {
		return errStorage
	}
	s.porch.revision++
	return nil
}

func (s *session) now() int64 { return s.porch.now().UnixMilli() }

func (p *Porch) Run(ctx context.Context, action string, fields map[string]any) (map[string]any, error) {
	return p.RunWithAuthor(ctx, action, fields, nil)
}

func (p *Porch) RunWithAuthor(ctx context.Context, action string, fields map[string]any, author func(func(int64, string, string) error) error) (map[string]any, error) {
	var in input
	data, err := json.Marshal(fields)
	if err != nil || json.Unmarshal(data, &in) != nil {
		return nil, errInvalid
	}
	paced := action == "pace" || action == "autoSync"
	if paced && (in.Days == nil || *in.Days < 0 || *in.Days > 30 || action == "autoSync" && (!in.Consent || *in.Days == 0)) {
		return nil, errInvalid
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	in.Card.Island = nil
	in.Card.GitHubLogin = ""
	s, err := p.open(ctx)
	if err != nil {
		return nil, err
	}
	s.author = author
	// A revoked or missing porch cannot be recreated by an old approval.
	if paced && (s.self == nil || in.FishID != s.self.FishID || action == "autoSync" && *in.Days != s.VisitDays) {
		return nil, errStale
	}
	if s.self == nil {
		s.self, err = NewIdentity()
		if err != nil {
			return nil, err
		}
		s.Identity = s.self.Secret()
		if err := s.save(); err != nil {
			return nil, err
		}
	}
	if s.expirePairs() {
		if err := s.save(); err != nil {
			return nil, err
		}
	}
	if err := s.run(action, in); err != nil {
		return nil, err
	}
	return s.view(), nil
}

func (s *session) run(action string, in input) error {
	id := in.FishID
	switch action {
	case "state":
		return nil
	case "sync":
		return s.sync()
	case "autoSync":
		return s.autoSync(in)
	case "pace":
		s.VisitDays = *in.Days
	case "islandStats":
		stats, err := s.porch.islands.request(s.ctx, islandStatsURL, "", nil)
		if err != nil {
			return err
		}
		s.extra["totalClaimed"] = stats["totalClaimed"]
		return nil
	case "islandClaim":
		return s.claimIsland(in, false)
	case "islandUnpublish":
		if in.FishID != s.self.FishID || s.Card == nil || s.Card.Card.GitHubLogin == "" {
			return errStale
		}
		in.Card = s.Card.Card
		in.Card.GitHubLogin = ""
		in.Card.Island = nil
		in.On = nil
		fallthrough
	case "publish":
		in.Card.FishID = s.self.FishID
		var err error
		if in.On != nil && *in.On {
			err = s.claimIsland(in, true)
		} else {
			err = s.saveCard(in.Card, nil)
		}
		if err != nil || s.Hidden {
			return err
		}
		return s.sendPublication()
	case "hidden", "sharePulse", "receiveGuests", "pin":
		if in.On == nil {
			return errInvalid
		}
		switch action {
		case "hidden":
			if s.Hidden != *in.On {
				s.Hidden = *in.On
				s.HostingPending = s.Card != nil
				s.porch.preview = nil
				if err := s.savePublication(); err != nil {
					return err
				}
				return s.sendPublication()
			}
		case "sharePulse":
			s.SharePulse = *in.On
		case "receiveGuests":
			s.ReceiveGuests = *in.On
		case "pin":
			n := s.Neighbors[id]
			if n == nil {
				return errGone
			}
			n.Pinned = 0
			if *in.On {
				n.Pinned = s.now()
			}
		}
	case "hostDailyCap", "perNeighborDailyCap":
		if in.Cap != nil && *in.Cap < 1 {
			return errInvalid
		}
		if action == "hostDailyCap" {
			s.HostDailyCap = in.Cap
		} else {
			s.PerNeighborDailyCap = in.Cap
		}
	case "remove", "block":
		if s.Neighbors[id] == nil && s.Pending[id] == nil {
			return errGone
		}
		delete(s.Neighbors, id)
		delete(s.Pending, id)
		for k, v := range s.Visits {
			if v.peer().Card.FishID == id {
				s.removeVisit(k)
			}
		}
		s.Outbox = slices.DeleteFunc(s.Outbox, func(m outgoing) bool { return m.To == id })
		if action == "block" {
			s.Blocked[id] = true
		}
		s.porch.preview = nil
	case "dismiss":
		s.dismiss(id)
	case "invite", "preview", "accept", "pulse":
		if s.Hidden || s.HostingPending || s.Card == nil {
			return errGone
		}
		switch action {
		case "invite":
			return s.invite()
		case "preview":
			return s.previewInvite()
		case "accept":
			return s.accept(id)
		case "pulse":
			return s.pulse()
		}
	case "draft":
		return s.draft(in)
	case "visit":
		return s.startVisit(in)
	case "continue":
		return s.resumeVisit(in)
	case "cancelVisit":
		if s.Visits[in.ID] == nil {
			return errStale
		}
		s.cancelVisit(in.ID)
	case "read", "keep":
		for i := range s.Postcards {
			c := &s.Postcards[i]
			if c.ID != in.ID {
				continue
			}
			if action == "keep" {
				c.Kept = true
			} else {
				c.Read = true
			}
			return s.save()
		}
		return errStale
	default:
		return errInvalid
	}
	return s.save()
}

func (s *session) pulse() error {
	if !s.SharePulse {
		return errInvalid
	}
	const interval = 180 * time.Second
	now := s.porch.now()
	method := "GET"
	if s.porch.pulseDue.IsZero() && s.LastPulse != 0 {
		s.porch.pulseDue = now.Add(interval)
	}
	if !now.Before(s.porch.pulseDue) {
		rollback := now.UnixMilli() < s.LastPulse
		s.LastPulse = now.UnixMilli()
		if err := s.save(); err != nil {
			return err
		}
		s.porch.pulseDue = now.Add(interval)
		if !rollback {
			method = "POST"
		}
	}
	data, err := s.porch.Client.request(s.ctx, method, "/api/ocean/v1/pulse", nil, nil)
	if err != nil {
		return err
	}
	var pulse struct {
		Online *int `json:"online"`
		Today  *int `json:"today"`
	}
	if json.Unmarshal(data, &pulse) != nil || pulse.Online == nil || pulse.Today == nil {
		return errOffline
	}
	s.extra["pulse"] = pulse
	return nil
}
