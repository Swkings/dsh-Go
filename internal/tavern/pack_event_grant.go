package tavern

import (
	"crypto/rand"
	"errors"
	"slices"
)

// Registry identifies one set of bound declarations. A fresh ID keeps a
// revoked plan from becoming eligible again on regranting the same registry.
type packEventGrant struct {
	Registry string
	ID       string
}

var (
	errPackStateUnavailable   = errors.New("tavern/director-pack-state-unavailable")
	errPackStateStale         = errors.New("tavern/director-pack-state-stale")
	errPackPromptsUnavailable = errors.New("tavern/director-pack-prompts-unavailable")
	errPackPromptsStale       = errors.New("tavern/director-pack-prompts-stale")
)

func hasPackPrompt(h packEventHandler) bool {
	return slices.ContainsFunc(h.actions, func(raw any) bool { return raw.(storyObject)["type"] == "prompt" })
}

func (cfg *packEventConfig) promptRegistry(t tree, leaf int) string {
	c := cfg.admitState(t, leaf)
	if !slices.ContainsFunc(c.handlers, hasPackPrompt) {
		return ""
	}
	return cfg.grantRegistry(c)
}

// Local actions tolerate an invalid sibling domain, while grants require
// the complete active ledger to pass the branch check.
func (cfg *packEventConfig) grantRegistry(c packEventComposition) string {
	if len(c.handlers) != len(cfg.composition.handlers) {
		return ""
	}
	return cfg.registry(c)
}

func (l *Library) SetDirectorPackPrompts(cardID, id string, enabled bool, expectedRegistry string) (DirectorState, error) {
	return l.setPackEventGrant(cardID, id, enabled, expectedRegistry, false)
}

func (l *Library) SetDirectorPackStateEvents(cardID, id string, enabled bool, expectedRegistry string) (DirectorState, error) {
	return l.setPackEventGrant(cardID, id, enabled, expectedRegistry, true)
}

func (l *Library) setPackEventGrant(cardID, id string, enabled bool, expectedRegistry string, state bool) (DirectorState, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy[id] {
		return DirectorState{}, errShelfBusy
	}
	path, err := l.path(cardID, id)
	if err != nil {
		return DirectorState{}, err
	}
	t, err := readTree(path)
	if err != nil {
		return DirectorState{}, err
	}
	target := &t[0].PackPromptGrant
	registryFor := (*packEventConfig).promptRegistry
	unavailable, stale := errPackPromptsUnavailable, errPackPromptsStale
	if state {
		target = &t[0].PackStateGrant
		registryFor = (*packEventConfig).stateRegistry
		unavailable, stale = errPackStateUnavailable, errPackStateStale
	}
	grant := *target
	if enabled {
		host, err := l.hostGameplay(path, t)
		if err != nil {
			return DirectorState{}, err
		}
		registry := registryFor(host.events, t, t.leaf())
		if registry == "" {
			return DirectorState{}, unavailable
		}
		if registry != expectedRegistry {
			return DirectorState{}, stale
		}
		if grant == nil || grant.Registry != registry {
			grant = &packEventGrant{Registry: registry, ID: rand.Text()}
		}
	} else {
		grant = nil
	}
	if grant != *target {
		*target = grant
		if state {
			// A prompt permission tied to an old state grant cannot be reused.
			t[0].PackPromptGrant = nil
		}
		if save(path+".tree", encoded(t)) != nil {
			return DirectorState{}, errShelfStorage
		}
		l.stopDirector(path)
	}
	return l.directorState(path, t)
}
