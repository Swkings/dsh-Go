package tavern

import (
	"crypto/rand"
	"errors"
	"slices"
)

// Registry identifies one set of bound declarations. A fresh ID keeps a
// revoked plan from becoming eligible again on regranting the same registry.
type packPromptGrant struct {
	Registry string
	ID       string
}

var (
	errPackPromptsUnavailable = errors.New("tavern/director-pack-prompts-unavailable")
	errPackPromptsStale       = errors.New("tavern/director-pack-prompts-stale")
)

func hasPackPrompt(h packEventHandler) bool {
	return slices.ContainsFunc(h.actions, func(raw any) bool { return raw.(storyObject)["type"] == "prompt" })
}

func (cfg *packEventConfig) promptRegistry(t tree, leaf int) string {
	c := cfg.onBranch(t, leaf)
	if !slices.ContainsFunc(c.handlers, hasPackPrompt) {
		return ""
	}
	return cfg.promptRegistryFor(c)
}

// Local actions tolerate an invalid sibling domain, while prompts require
// the complete active ledger to pass the branch check.
func (cfg *packEventConfig) promptRegistryFor(c packEventComposition) string {
	if len(c.handlers) != len(cfg.composition.handlers) {
		return ""
	}
	return cfg.registry(c)
}

func (l *Library) SetDirectorPackPrompts(cardID, id string, enabled bool, expectedRegistry string) (DirectorState, error) {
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
	grant := t[0].PackPromptGrant
	if enabled {
		host, err := l.hostGameplay(path, t)
		if err != nil {
			return DirectorState{}, err
		}
		registry := host.events.promptRegistry(t, t.leaf())
		if registry == "" {
			return DirectorState{}, errPackPromptsUnavailable
		}
		if registry != expectedRegistry {
			return DirectorState{}, errPackPromptsStale
		}
		if grant == nil || grant.Registry != registry {
			grant = &packPromptGrant{Registry: registry, ID: rand.Text()}
		}
	} else {
		grant = nil
	}
	if grant != t[0].PackPromptGrant {
		t[0].PackPromptGrant = grant
		if save(path+".tree", encoded(t)) != nil {
			return DirectorState{}, errShelfStorage
		}
		l.stopDirector(path)
	}
	return l.directorState(path, t)
}
