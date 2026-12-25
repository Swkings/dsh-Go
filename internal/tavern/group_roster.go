package tavern

import (
	"cmp"
	"errors"
	"os"
	"strings"
)

var (
	errGroupSpeaker = errors.New("tavern/group-speaker")
	errNoGroup      = errors.New("tavern/group-not-found")
)

type groupRoster struct {
	*Group
	director       *directorPlan
	directorEvents map[string]string
	cards          map[string]macroCard
	all, active    string
}

func (l *Library) roster(g *Group) (*groupRoster, error) {
	if g == nil {
		return nil, nil
	}
	r := &groupRoster{Group: g, cards: map[string]macroCard{}}
	var all, active []string
	for _, member := range g.Members {
		card, err := l.macroCard(member.CharacterID)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		r.cards[card.ID] = card
		name := cmp.Or(card.Nickname, card.Name)
		all = append(all, name)
		if !member.Muted {
			active = append(active, name)
		}
	}
	r.all, r.active = strings.Join(all, ", "), strings.Join(active, ", ")
	return r, nil
}

func (r *groupRoster) speaker(id string) (GroupMember, error) {
	for _, m := range r.Members {
		if m.CharacterID == id && r.cards[id].ID != "" {
			return m, nil
		}
	}
	return GroupMember{}, errGroupSpeaker
}
