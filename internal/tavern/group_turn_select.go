package tavern

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

func (r *groupRoster) plan(t tree, leaf int, text, speaker string, random func() float64) ([]GroupMember, error) {
	if speaker != "" {
		m, err := r.speaker(speaker)
		if err != nil {
			return nil, err
		}
		return []GroupMember{m}, nil
	}
	var members []GroupMember
	for _, m := range r.Members {
		if !m.Muted && r.cards[m.CharacterID].ID != "" {
			members = append(members, m)
		}
	}
	switch r.Activation {
	case "manual":
		return nil, nil
	case "director":
		return nil, errors.New("tavern/group-director-unavailable")
	case "randomPool":
		spoken := map[string]bool{}
		if text == "" {
			for i := leaf; i != 0 && t[i].role() != "user"; i = t[i].Parent {
				if t[i].visible() && !t[i].isNarrator() {
					spoken[t[i].SpeakerID] = true
				}
			}
		}
		var pool []GroupMember
		for _, m := range members {
			if !spoken[m.CharacterID] {
				pool = append(pool, m)
			}
		}
		if len(pool) == 0 {
			for _, m := range members {
				if len(members) == 1 || t[leaf].role() == "user" || t[leaf].SpeakerID != m.CharacterID {
					pool = append(pool, m)
				}
			}
		}
		if len(pool) == 0 {
			return nil, nil
		}
		return []GroupMember{pool[int(random()*float64(len(pool)))]}, nil
	case "natural":
		members = r.natural(members, t[leaf], text, random)
	case "listOrder":
	default:
		return nil, errors.New("tavern/group-activation")
	}
	if r.MaxSpeakersPerTurn < 1 {
		return nil, errors.New("tavern/group-limit")
	}
	return members[:min(len(members), r.MaxSpeakersPerTurn)], nil
}

// Match the original ST word boundaries. A shared token belongs to the first
// eligible card, but the text's mention order determines the speaking order.
var groupWord = regexp.MustCompile(`\b\w+\b`)

func (r *groupRoster) natural(members []GroupMember, last node, text string, random func() float64) []GroupMember {
	if len(members) == 0 {
		return nil
	}
	banned := ""
	if text == "" {
		if last.visible() {
			text = last.text("mes")
		}
		if !r.AllowSelfResponses && last.role() != "user" {
			banned = last.text("name")
		}
	}
	var selected []GroupMember
	seen := map[string]bool{}
	add := func(m GroupMember) {
		if !seen[m.CharacterID] {
			selected = append(selected, m)
			seen[m.CharacterID] = true
		}
	}
	names := map[string]GroupMember{}
	for _, m := range members {
		name := r.cards[m.CharacterID].Name
		if name == banned {
			continue
		}
		for _, word := range groupWord.FindAllString(name, -1) {
			key := strings.ToLower(word)
			if _, ok := names[key]; !ok {
				names[key] = m
			}
		}
	}
	for _, word := range groupWord.FindAllString(text, -1) {
		if m, ok := names[strings.ToLower(word)]; ok {
			add(m)
		}
	}
	// Preserve the original draw order, including the one-element shuffle.
	shuffled := slices.Clone(members)
	for n := len(members); n > 0; n-- {
		i := int(random() * float64(n))
		shuffled[i], shuffled[n-1] = shuffled[n-1], shuffled[i]
	}
	var chatty []GroupMember
	for _, m := range shuffled {
		if r.cards[m.CharacterID].Name == banned {
			continue
		}
		if m.Talkativeness >= random() {
			add(m)
		}
		if m.Talkativeness > 0 {
			chatty = append(chatty, m)
		}
	}
	if len(selected) == 0 {
		if len(chatty) == 0 {
			chatty = members
		}
		add(chatty[int(random()*float64(len(chatty)))])
	}
	return selected
}
