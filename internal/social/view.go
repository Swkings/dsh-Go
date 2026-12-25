package social

import (
	"cmp"
	"slices"
)

func publicText(text string) string {
	if RequirePublicText(text) != nil {
		return "•••"
	}
	return text
}

func publicCard(card Card) Card {
	card.FishName = publicText(card.FishName)
	card.OwnerAlias = publicText(card.OwnerAlias)
	card.GreetingLine = publicText(card.GreetingLine)
	card.PublicPersona = publicText(card.PublicPersona)
	card.GitHubLogin = publicText(card.GitHubLogin)
	card.Tags = slices.Clone(card.Tags)
	for i, t := range card.Tags {
		card.Tags[i] = publicText(t)
	}
	return card
}

func (s *session) view() map[string]any {
	out := s.extra
	out["fishId"] = s.self.FishID
	out["hidden"] = s.Hidden
	out["hostingPending"] = s.HostingPending
	out["sharePulse"] = s.SharePulse
	out["receiveGuests"] = s.ReceiveGuests
	out["hostDailyCap"] = s.HostDailyCap
	out["perNeighborDailyCap"] = s.PerNeighborDailyCap
	out["visitDays"] = s.VisitDays
	out["outbox"] = len(s.Outbox)
	if s.Card != nil {
		out["card"] = publicCard(s.Card.Card)
	}
	if s.Claimed != nil {
		out["claimedIsland"] = s.Claimed
	}
	now := s.porch.now()
	peers := make([]*neighbor, 0, len(s.Neighbors))
	for _, n := range s.Neighbors {
		peers = append(peers, n)
	}
	slices.SortFunc(peers, func(a, b *neighbor) int {
		return cmp.Or(cmp.Compare(b.Pinned, a.Pinned), cmp.Compare(b.PairedAt, a.PairedAt), cmp.Compare(a.Peer.Card.FishID, b.Peer.Card.FishID))
	})
	neighbors := make([]map[string]any, 0, len(peers))
	for _, n := range peers {
		view := map[string]any{"card": publicCard(n.Peer.Card), "pairedAt": n.PairedAt, "pinned": n.Pinned != 0, "visitsToday": n.Trips.today(now)}
		if n.LastVisitAt != 0 {
			view["lastVisitAt"] = n.LastVisitAt
		}
		neighbors = append(neighbors, view)
	}
	pairs := make([]map[string]any, 0, len(s.Pending))
	for _, p := range s.Pending {
		row := map[string]any{"card": publicCard(p.Peer.Card), "sentAt": p.SentAt}
		if p.Refused != "" {
			row["refused"] = p.Refused
		}
		pairs = append(pairs, row)
	}
	visits := make([]map[string]any, 0, len(s.Visits))
	for key, v := range s.Visits {
		visits = append(visits, map[string]any{
			"id": key, "role": v.Role, "peer": publicCard(v.peer().Card),
			"own": publicCard(v.own().Card), "deadline": v.Deadline, "transcript": v.Transcript,
			"needsReply": v.ready(s), "phase": v.Phase, "gift": v.Gift, "note": v.Note,
			"guestGift": v.GuestGift, "hostGift": v.HostGift,
		})
	}
	slices.SortFunc(visits, func(a, b map[string]any) int { return cmp.Compare(a["deadline"].(int64), b["deadline"].(int64)) })
	out["neighbors"] = neighbors
	out["pendingPairs"] = pairs
	out["visits"] = visits
	if s.Postcards == nil {
		s.Postcards = []postcard{}
	}
	out["postcards"] = s.Postcards
	return out
}
