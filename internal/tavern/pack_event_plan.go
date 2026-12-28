package tavern

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"slices"
)

// Capture one set of definitions for planning and the reply. A group speaker
// can contribute books and regexes, never its event or state authority.
type hostGameplay struct {
	card   fields
	every  int
	packs  directorPacks
	state  *packStateConfig
	story  *packStoryConfig
	events *packEventConfig
}

func (l *Library) hostGameplay(path string, t tree) (hostGameplay, error) {
	data, own, err := l.cardDefinitions(filepath.Dir(path))
	if err != nil {
		return hostGameplay{}, err
	}
	card, every, err := projectDirectorCard(data, own)
	if err != nil {
		return hostGameplay{every: every}, err
	}
	packs, sources, err := l.packDefinitions(path)
	if err != nil {
		return hostGameplay{}, err
	}
	host := hostGameplay{card: card, packs: packs, every: packDirectorEvery(every, sources)}
	host.state = t.currentPackState(card, packs, sources)
	host.story = t.composePackStory(card, packs, sources, host.state)
	if native := host.state.nativeEvents(); native != nil {
		native.composition.checkHost(data, own)
		host.events = native
		return host, nil
	}
	if len(sources) != 0 {
		dshgo, _ := storyJSON(encoded(own)).(storyObject)
		c := composePackEvents(dshgo, packs, sources)
		c.checkHost(data, own)
		if c.present {
			host.events = &packEventConfig{c, c.snapshot(packs, sources)}
			if c.story != nil && len(c.handlers) > 0 && (host.story == nil || !host.story.protected) {
				host.story = host.events.storyConfig()
			}
		}
	}
	return host, nil
}

type packEventConfig struct {
	composition packEventComposition
	snapshot    packEventSnapshot
}

type eventTarget struct {
	Name     string `json:"name"`
	WireName string `json:"wireName"`
}

// Keep the admitted handler list local. The planner only needs a name and
// its exact source-specific selector, without private actions or source IDs.
func (cfg *packEventConfig) admitted(t tree, leaf int) packEventComposition {
	c := cfg.admitState(t, leaf)
	if !slices.ContainsFunc(c.handlers, hasPackPrompt) {
		return c
	}
	if grant := t[0].PackPromptGrant; grant != nil && grant.Registry != "" && grant.Registry == cfg.grantRegistry(c) && grant.ID != "" {
		c.promptGrant = grant.ID
	} else {
		c.handlers = slices.DeleteFunc(slices.Clone(c.handlers), hasPackPrompt)
		c.issue("director_pack_prompts_disabled")
	}
	return c
}

func (cfg *packEventConfig) onBranch(t tree, leaf int) packEventComposition {
	if cfg == nil {
		return packEventComposition{}
	}
	c := cfg.composition
	c.checkBranch(t, leaf, false)
	return c
}

func (cfg *packEventConfig) registry(c packEventComposition) string {
	if len(c.handlers) == 0 {
		return ""
	}
	id := cfg.configID()
	if id == "" {
		return ""
	}
	refs := make([][2]string, 0, len(c.handlers))
	for _, h := range c.handlers {
		refs = append(refs, [2]string{h.wireName, h.id})
	}
	parts := []any{id, refs}
	if c.stateGrant != "" {
		parts = append(parts, "state", c.stateGrant)
	}
	if c.promptGrant != "" {
		parts = append(parts, c.promptGrant)
	}
	return fmt.Sprintf("pack-events-v2-%x", sha256.Sum256(encoded(parts)))
}

func (in *directorInput) projectPackEvents(cfg *packEventConfig, t tree, leaf int) {
	if cfg == nil {
		return
	}
	c := cfg.admitted(t, leaf)
	registry := cfg.registry(c)
	if registry == "" {
		return
	}
	in.registry = registry
	seen := map[string]bool{}
	for _, h := range c.handlers {
		if !seen[h.wireName] {
			in.EventMap = append(in.EventMap, eventTarget{h.name, h.wireName})
			seen[h.wireName] = true
		}
	}
}
