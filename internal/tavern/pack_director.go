package tavern

import (
	"crypto/sha256"
	"errors"
	"path/filepath"
	"slices"
)

// Director jobs use the host card even when a group only lists other speakers.
// The caller holds Library.mu. Never retain a catalog connection across model I/O.
type directorPacks []PackSnapshot

// Only the suggested interval crosses into the settings panel. A malformed
// director replaces earlier options, while a missing field inherits them.
func packDirectorEvery(card int, sources []packDefinitionSource) int {
	for _, source := range slices.Backward(sources) {
		own, _ := source.manifest["dshgo"].(storyObject)
		raw, exists := own["director"]
		if !exists {
			continue
		}
		options, ok := raw.(storyObject)
		if !ok {
			return 1
		}
		every, exists := options["every"]
		if !exists {
			continue
		}
		if n, ok := stateNativeInt(every); ok && n >= 1 && n <= 1000 {
			return int(n)
		}
		return 1
	}
	return card
}

func (l *Library) directorPacks(path string) (directorPacks, error) {
	s, err := l.packCatalog(false)
	if errors.Is(err, errPackMissing) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer s.db.Close()
	var packs directorPacks
	for _, scope := range packScopes(filepath.Base(filepath.Dir(path)), filepath.Base(path), nil) {
		snapshot, err := s.scope(scope)
		if err != nil {
			return nil, err
		}
		if len(snapshot.Bindings) != 0 {
			packs = append(packs, snapshot)
		}
	}
	return packs, nil
}

func (p directorPacks) digest() [32]byte {
	// Version withdrawal changes availability issues without editing the binding.
	// Include both facts locally and leave pre-pack plans unchanged on empty scopes.
	if len(p) == 0 {
		return [32]byte{}
	}
	var facts []any
	for _, snapshot := range p {
		fact := snapshot.fact()
		facts = append(facts, snapshot.Scope, fact.token, fact.unavailable)
		for _, b := range snapshot.Bindings {
			facts = append(facts, []any{b.BindingID, b.BindingRevision, b.PackRef, b.Enabled, b.Removed, b.Order, b.OnceEpoch})
		}
	}
	return sha256.Sum256(encoded(facts))
}

func (p directorPacks) books(l *Library) ([]worldBook, error) {
	if len(p) == 0 {
		return nil, nil
	}
	s, err := l.packCatalog(false)
	if err != nil {
		return nil, err
	}
	defer s.db.Close()
	var books []worldBook
	for _, snapshot := range p {
		fact := snapshot.fact()
		for _, b := range snapshot.Bindings {
			if !fact.active(b) {
				continue
			}
			res, err := s.boundResources(snapshot.Scope, b, true, false)
			if err != nil {
				return nil, err
			}
			books = append(books, res.books...)
		}
	}
	return books, nil
}

// A non-speaking host contributes no books or regex to a group reply. Its
// director plan still depends on that scope through speaker selection and beat.
func (p directorPacks) trackHost(turn *packTurn, host string) {
	scope := PackScope{"character", host}
	if slices.Contains(turn.scopes, scope) {
		return
	}
	var fact scopeFact
	for _, snapshot := range p {
		if snapshot.Scope == scope {
			fact = snapshot.fact()
		}
	}
	turn.scopes = append(turn.scopes, scope)
	turn.facts = append(turn.facts, fact)
}
