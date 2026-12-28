package tavern

import (
	"errors"
	"maps"
	"slices"
)

// Capture the same set for the entire turn, including all speakers. A catalog
// connection is never held across a model request or UI callback.
type packTurn struct {
	events  *packEventConfig
	story   *packStoryConfig
	state   *packStateConfig
	scopes  []PackScope
	facts   []scopeFact
	books   []worldBook
	sources map[[2]string]packWorldSource
	rules   map[PackScope][]*packRegexBatch
}

type scopeFact struct {
	token       PackRevision
	unavailable []string
}

func (snapshot PackSnapshot) fact() scopeFact {
	f := scopeFact{token: snapshot.Token}
	// With no binding, merely installing an unrelated first pack should
	// not invalidate a request that was already in flight.
	if f.token.Revision == 0 {
		f.token.DomainID = ""
	}
	for _, issue := range snapshot.Issues {
		if issue["code"] != "version_unavailable" && issue["code"] != "version_not_found" {
			continue
		}
		if id, ok := issue["bindingId"].(string); ok {
			f.unavailable = append(f.unavailable, id)
		}
	}
	return f
}

func (f scopeFact) active(b PackBinding) bool {
	return b.Enabled && !b.Removed && !slices.Contains(f.unavailable, b.BindingID)
}

func packScopes(card, chat string, group *groupRoster) []PackScope {
	scopes := []PackScope{{Kind: "global"}}
	if group == nil {
		scopes = append(scopes, PackScope{"character", card})
	} else {
		for _, member := range group.Members {
			if group.cards[member.CharacterID].ID != "" {
				scopes = append(scopes, PackScope{"character", member.CharacterID})
			}
		}
	}
	if chat != "" {
		scopes = append(scopes, PackScope{"chat", chat})
	}
	return scopes
}

func (s packStore) boundResources(scope PackScope, b PackBinding, books, regex bool) (packResources, error) {
	v, err := s.boundVersion(b.PackRef)
	if err != nil {
		return packResources{}, err
	}
	if v == nil || v.Removed {
		return packResources{}, errPackRevision
	}
	return s.resources(scope, b, v, books, regex)
}

func (l *Library) capturePacks(card, chat string, group *groupRoster, books bool) (*packTurn, error) {
	p := &packTurn{scopes: packScopes(card, chat, group)}
	host := PackScope{"character", card}
	hostOutsideGroup := books && group != nil && !slices.Contains(p.scopes, host)
	if hostOutsideGroup {
		p.scopes = append(p.scopes, host)
	}
	p.facts = make([]scopeFact, len(p.scopes))
	s, err := l.packCatalog(false)
	if errors.Is(err, errPackMissing) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	defer s.db.Close()
	p.rules = map[PackScope][]*packRegexBatch{}
	p.sources = map[[2]string]packWorldSource{}
	for i, scope := range p.scopes {
		snapshot, err := s.scope(scope)
		if err != nil {
			return nil, err
		}
		p.facts[i] = snapshot.fact()
		// A host outside the roster can supply a story but no speaker resources.
		if hostOutsideGroup && scope == host {
			continue
		}
		for _, b := range snapshot.Bindings {
			if !p.facts[i].active(b) {
				continue
			}
			res, err := s.boundResources(scope, b, books, true)
			if err != nil {
				return nil, err
			}
			p.books = append(p.books, res.books...)
			if len(res.files) > 0 {
				p.rules[scope] = append(p.rules[scope], &res.packRegexBatch)
			}
			maps.Copy(p.sources, res.sources)
		}
	}
	return p, nil
}

func (p *packTurn) check(l *Library) error {
	s, err := l.packCatalog(false)
	if errors.Is(err, errPackMissing) {
		for _, f := range p.facts {
			if f.token.Revision != 0 {
				return errPackRevision
			}
		}
		return nil
	}
	if err != nil {
		return err
	}
	defer s.db.Close()
	for i, scope := range p.scopes {
		current, err := s.scope(scope)
		if err != nil {
			return err
		}
		before, after := p.facts[i], current.fact()
		if before.token != after.token || !slices.Equal(before.unavailable, after.unavailable) {
			return errPackRevision
		}
	}
	return nil
}

func (m *macroContext) addPackRegex(kind string) error {
	if m.packs == nil {
		return nil
	}
	for _, scope := range m.packs.scopes {
		if scope.Kind != kind || kind == "character" && scope.TargetID != m.ID {
			continue
		}
		for _, batch := range m.packs.rules[scope] {
			if err := batch.resolveRegex(); err != nil {
				return err
			}
			m.regex.add(batch.regex, false)
		}
	}
	return nil
}
