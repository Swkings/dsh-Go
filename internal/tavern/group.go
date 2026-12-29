package tavern

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
	"math"
	random "math/rand/v2"
	"os"
	"slices"
	"strings"
)

type Group struct {
	Title              string        `json:"title"`
	Activation         string        `json:"activation"`
	Members            []GroupMember `json:"members"`
	MaxSpeakersPerTurn int           `json:"maxSpeakersPerTurn"`
	AllowSelfResponses bool          `json:"allowSelfResponses"`
}

type GroupMember struct {
	CharacterID   string  `json:"characterId"`
	Talkativeness float64 `json:"talkativeness"`
	Muted         bool    `json:"muted"`
	ModelRole     string  `json:"modelRole"`
}

// Decode the header only. As with single chats, a damaged tree is reported
// when opened and must not hide the other conversations on the shelf.
func groupTitle(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	d := json.NewDecoder(file)
	var header struct{ Group struct{ Title string } }
	if token, err := d.Token(); err != nil || token != json.Delim('[') || d.Decode(&header) != nil {
		return ""
	}
	return header.Group.Title
}

func (l *Library) prepareGroup(g *Group, prior *Group) (*groupRoster, error) {
	if strings.TrimSpace(g.Title) == "" {
		return nil, errors.New("tavern/group-title")
	}
	if g.MaxSpeakersPerTurn < 1 {
		return nil, errors.New("tavern/group-limit")
	}
	switch g.Activation {
	case "natural", "listOrder", "randomPool", "manual", "director":
	default:
		return nil, errors.New("tavern/group-activation")
	}
	invalid := errors.New("tavern/group-members")
	seen := map[string]bool{}
	for _, m := range g.Members {
		if !idPattern.MatchString(m.CharacterID) || seen[m.CharacterID] {
			return nil, invalid
		}
		seen[m.CharacterID] = true
		if m.ModelRole != "main" && m.ModelRole != "helper" {
			return nil, errors.New("tavern/group-model")
		}
		if math.IsNaN(m.Talkativeness) || m.Talkativeness < 0 || m.Talkativeness > 1 {
			return nil, errors.New("tavern/group-talkativeness")
		}
	}
	roster, err := l.roster(g)
	if err != nil {
		return nil, err
	}
	// A migrated group can keep an absent card, but cannot add a new absent one.
	for id := range seen {
		if _, ok := roster.cards[id]; ok {
			continue
		}
		if prior == nil || !slices.ContainsFunc(prior.Members, func(m GroupMember) bool { return m.CharacterID == id }) {
			return nil, invalid
		}
	}
	return roster, nil
}

func (l *Library) NewGroup(cardID, user string, group Group, greetings bool) (Chat, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.clearScriptContext()
	host, err := l.card(cardID)
	if err != nil {
		return Chat{}, err
	}
	roster, err := l.prepareGroup(&group, nil)
	if err != nil {
		return Chat{}, err
	}
	id := rand.Text()
	path, err := l.path(cardID, id)
	if err != nil {
		return Chat{}, err
	}
	header, err := l.newHeader(host.Name, user)
	if err != nil {
		return Chat{}, err
	}
	header.Title, header.Group = group.Title, &group
	t := tree{header}
	var before, after macroVars
	if greetings {
		before, err = l.globalVars()
		if err != nil {
			return Chat{}, err
		}
		packs, err := l.capturePacks(cardID, "", roster, false)
		if err != nil {
			return Chat{}, err
		}
		after = maps.Clone(before)
		for _, member := range group.Members {
			card := roster.cards[member.CharacterID]
			greeting := card.groupGreeting()
			if greeting == "" {
				continue
			}
			m := newMacros(card, header.user())
			m.group, m.global = roster, after
			m.packs = packs
			m.bindState(t, len(t)-1, id)
			if err = m.configureRegex(l, card.profile); err != nil {
				return Chat{}, err
			}
			m.history(t, t.chat(id))
			text := strings.ReplaceAll(m.expand(m.applyRegex(greeting, regexCall{placement: regexAI})), "\r", "")
			i := t.append(len(t)-1, messageRow(card.Name, text, false))
			t[i].SpeakerID = card.ID
			if err = t[i].putMacroState(m.snapshot()); err != nil {
				return Chat{}, err
			}
			after = m.global
		}
	}
	if err = l.initializeGreetings(path, t); err != nil {
		return Chat{}, err
	}
	return l.publishTree(cardID, id, path, t, before, after)
}

func (c Card) groupGreeting() string {
	var choices []string
	for _, text := range append([]string{c.Greeting}, c.Alternates...) {
		if text = trimWorldSpace(text); text != "" {
			choices = append(choices, text)
		}
	}
	if len(choices) == 0 {
		return ""
	}
	return choices[random.IntN(len(choices))]
}

func (l *Library) SetGroup(cardID, id string, group Group) (Chat, error) {
	path, err := l.path(cardID, id)
	if err != nil {
		return Chat{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy[id] {
		return Chat{}, errors.New("tavern/chat-busy")
	}
	t, err := readTree(path)
	if err != nil {
		return Chat{}, err
	}
	if t[0].Group == nil {
		return Chat{}, errNoGroup
	}
	if _, err = l.prepareGroup(&group, t[0].Group); err != nil {
		return Chat{}, err
	}
	t[0].Group, t[0].Title = &group, group.Title
	view, err := l.displayChat(cardID, id, t, nil)
	if err != nil {
		return Chat{}, err
	}
	return view.stored(path, save(path+".tree", encoded(t)))
}
