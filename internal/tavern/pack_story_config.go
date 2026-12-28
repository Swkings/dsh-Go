package tavern

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

const packConfigKey = "dshgoPackDefinitionConfigId"

// The private header and the branch reference are published by the same tree
// write. The portable message contains no definition or source documents.
type packStorySnapshot struct {
	Sources [32]byte
	Story   json.RawMessage
}

type packStoryConfig struct {
	id                  string
	story               *storyDefinition
	protected, fallback bool
	snapshot            packStorySnapshot
}

func (s packStorySnapshot) configID() string {
	return fmt.Sprintf("go-story-v1-%x", sha256.Sum256(encoded(s)))
}

func (l *Library) currentPackStory(path string, t tree, card fields) (*packStoryConfig, error) {
	packs, sources, err := l.packDefinitions(path)
	if err != nil {
		return nil, err
	}
	cfg := &packStoryConfig{fallback: true}
	raw := card["story"]
	state := card["stateDefinition"] != nil
	director, _ := storyJSON(card["director"]).(storyObject)
	events := director["eventRules"] != nil
	for _, source := range sources {
		ext, _ := source.manifest["dshgo"].(storyObject)
		d, _ := ext["director"].(storyObject)
		// A later definition cannot lift protection from a prior source.
		if d["secretSlots"] != nil {
			return &packStoryConfig{protected: true}, nil
		}
		_, declared := ext["state"]
		patches, _ := source.manifest["schemaPatches"].([]any)
		state = state || declared || len(patches) > 0
		events = events || d["eventRules"] != nil
		if story, present := ext["story"]; present {
			raw = encoded(story)
			cfg.fallback = false
		}
	}
	if cfg.fallback && len(t[0].PackStories) == 0 {
		return nil, nil
	}
	// A stateless snapshot cannot stand in for a state or event ledger.
	if state || events || card["storyVersion"] != nil && !storyVersionOne(storyJSON(card["storyVersion"])) {
		return cfg, nil
	}
	cfg.story = parseStory(storyJSON(raw), 1)
	if cfg.story != nil {
		cfg.snapshot = packStorySnapshot{Sources: packs.digest(), Story: encoded(storyJSON(raw))}
		cfg.id = cfg.snapshot.configID()
	}
	return cfg, nil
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
	s, found := t[0].PackStories[id]
	if !found || s.configID() != id {
		return nil, false
	}
	d := parseStory(storyJSON(s.Story), 1)
	if d == nil || storyInvalid(d.issues) {
		return nil, false
	}
	return &packStoryConfig{id: id, story: d, snapshot: s}, true
}

func (t tree) acceptsPackStory(leaf int) bool {
	if t.protectedBranch(leaf) {
		return false
	}
	if _, valid := t.savedPackStory(leaf); !valid {
		return false
	}
	saved := t.storyState(leaf)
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
	if t[0].PackStories == nil {
		t[0].PackStories = map[string]packStorySnapshot{}
	}
	t[0].PackStories[cfg.id] = cfg.snapshot
	saved[packConfigKey] = encoded(cfg.id)
}
