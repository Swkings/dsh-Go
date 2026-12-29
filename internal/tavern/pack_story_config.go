package tavern

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
)

const packConfigKey = "dshgoPackDefinitionConfigId"

// The private header and the branch reference are published by the same tree
// write. The portable message contains no definition or source documents.
type packStorySnapshot struct {
	Sources [32]byte
	Story   json.RawMessage
}

type packStoryConfig struct {
	id                              string
	story                           *storyDefinition
	state                           *packStateConfig
	events                          *packEventConfig
	eventHost                       fields
	protected, fallback, historical bool
	snapshot                        packStorySnapshot
}

func (s packStorySnapshot) configID() string {
	return fmt.Sprintf("go-story-v1-%x", sha256.Sum256(encoded(s)))
}

// An annotation's diagnostic path contains the author's original key. Filter
// once before this definition can produce a view or a portable failed turn.
func parsePackStory(raw json.RawMessage) *storyDefinition {
	d := parseStory(storyJSON(raw), 1)
	if d != nil {
		d.issues = slices.DeleteFunc(d.issues, func(item any) bool {
			return item.(storyObject)["kind"] == "unknown"
		})
	}
	return d
}

func (t tree) composePackStory(card fields, packs directorPacks, sources []packDefinitionSource, mixed *packStateConfig) *packStoryConfig {
	cfg := &packStoryConfig{fallback: true}
	raw := card["story"]
	state := card["stateDefinition"] != nil
	director, _ := storyJSON(card["director"]).(storyObject)
	events := director["eventRules"] != nil
	for _, source := range sources {
		ext, _ := source.manifest["dshgo"].(storyObject)
		d, _ := ext["director"].(storyObject)
		// A later definition cannot lift protection from a prior source.
		if source.protected() {
			return &packStoryConfig{protected: true}
		}
		_, declared := ext["state"]
		patches, _ := source.manifest["schemaPatches"].([]any)
		if declared || len(patches) > 0 {
			// An active state patch changes the host story's condition
			// domain even when no pack explicitly replaces that story.
			state = true
			cfg.fallback = false
		}
		events = events || d["eventRules"] != nil
		if story, present := ext["story"]; present {
			raw = encoded(story)
			cfg.fallback = false
		}
	}
	if mixed != nil && mixed.id != "" && mixed.story != nil {
		return mixed.storyConfig()
	}
	if cfg.fallback && raw != nil && len(t[0].PackEvents) != 0 {
		cfg.eventHost = card
	}
	if cfg.fallback && cfg.eventHost == nil && len(t[0].PackStories) == 0 && len(t[0].LegacyStories) == 0 {
		return nil
	}
	// A stateless snapshot cannot stand in for a state or event ledger.
	if state || events || card["storyVersion"] != nil && !storyVersionOne(storyJSON(card["storyVersion"])) {
		return cfg
	}
	cfg.story = parsePackStory(raw)
	if cfg.story != nil {
		cfg.snapshot = packStorySnapshot{Sources: packs.digest(), Story: encoded(storyJSON(raw))}
		cfg.id = cfg.snapshot.configID()
	}
	return cfg
}

func (cfg *packStateConfig) storyConfig() *packStoryConfig {
	return &packStoryConfig{id: cfg.id, story: cfg.story, state: cfg, fallback: cfg.fallback, historical: cfg.snapshot.LegacyCheck != ""}
}

func (t tree) savedPackStory(leaf int) (*packStoryConfig, bool) {
	raw := t.storyState(leaf)[packConfigKey]
	if raw == nil {
		return nil, true
	}
	var id string
	if json.Unmarshal(raw, &id) != nil {
		return nil, false
	}
	if _, mixed := t[0].PackStates[id]; mixed {
		cfg, valid := t.savedPackState(leaf)
		if !valid || cfg.story == nil {
			return nil, false
		}
		return cfg.storyConfig(), true
	}
	if snapshot, mixed := t[0].PackEvents[id]; mixed {
		c, valid := t.savedPackEvents(leaf)
		if !valid || c.story == nil {
			return nil, false
		}
		return (&packEventConfig{*c, snapshot}).storyConfig(), true
	}
	s, found := t[0].PackStories[id]
	legacy, historical := t[0].LegacyStories[id]
	if historical {
		if !legacy.matches(id) {
			return nil, false
		}
		s = legacy.Snapshot
	} else if !found || s.configID() != id {
		return nil, false
	}
	d := parsePackStory(s.Story)
	if d == nil || storyInvalid(d.issues) {
		return nil, false
	}
	return &packStoryConfig{id: id, story: d, snapshot: s, historical: historical}, true
}

func (cfg *packStoryConfig) accepts(t tree, leaf int, saved fields) bool {
	if cfg.events != nil {
		c := cfg.events.composition
		return !t.protectedBranch(leaf) && c.acceptsEventHistory(t, leaf, saved) && c.validHostValue(saved)
	}
	if cfg.state == nil {
		return t.acceptsPackStory(leaf)
	}
	if t.protectedBranch(leaf) {
		return false
	}
	previous, valid := t.savedPackState(leaf)
	if cfg.historical {
		// A verified archive can be inspected without activating its bindings.
		return valid && previous != nil && previous.id == cfg.id
	}
	return valid && cfg.state.permits(previous, saved, false)
}

func (t tree) acceptsPackStory(leaf int) bool {
	if t.protectedBranch(leaf) {
		return false
	}
	cfg, valid := t.savedPackStory(leaf)
	if !valid || cfg != nil && (cfg.state != nil || cfg.events != nil && !cfg.events.composition.storyFromPack) {
		return false
	}
	saved := t.storyState(leaf)
	// A matching current binding is not evidence that the old branch was
	// valid. Check its progress against the archived story first.
	if cfg != nil && (cfg.historical || cfg.events != nil) && storyInvalid(cfg.story.checkRuntime(storyJSON(saved[storyKey]), nil)) {
		return false
	}
	if saved["dshgoStateRuntime"] != nil || saved[eventKey] != nil {
		return false
	}
	if v := saved["messageVariables"]; v != nil {
		vars, ok := storyJSON(v).(storyObject)
		if !ok {
			return false
		}
		if _, declared := vars["dshgo"]; declared {
			return false
		}
	}
	return true
}

func (cfg *packStoryConfig) adopt(t tree, saved fields) {
	if cfg.events != nil {
		// A card chapter alone cannot create an event ledger. Its ordinary
		// history stays portable until a pack handler really commits.
		if cfg.events.composition.storyFromPack {
			cfg.events.snapshot.adopt(t, saved)
		}
		return
	}
	if cfg.state != nil {
		cfg.state.adopt(t, saved)
		return
	}
	if t[0].PackStories == nil {
		t[0].PackStories = map[string]packStorySnapshot{}
	}
	t[0].PackStories[cfg.id] = cfg.snapshot
	saved[packConfigKey] = encoded(cfg.id)
}
