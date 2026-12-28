package tavern

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
)

type packStateConfig struct {
	id          string
	events      *packEventComposition
	story       *storyDefinition
	composition packStateComposition
	active      packRuleSources
	snapshot    packStateSnapshot
	versions    []string
	fallback    bool
}

// Preserve the original rule slots and their source order. The flattened
// state alone cannot distinguish two bindings that use the same rule id.
type packStateSnapshot struct {
	Sources        [32]byte
	Host           json.RawMessage `json:",omitempty"`
	Bindings       []packStateDeclaration
	Story          json.RawMessage `json:",omitempty"`
	LegacyVersion  string          `json:",omitempty"`
	LegacyCheck    string          `json:",omitempty"`
	LegacyVersions []string        `json:",omitempty"`
}

// Keep the checksum of previously imported single-source histories stable.
func (s *packStateSnapshot) bindLegacyVersions(versions []string) {
	if len(versions) == 1 {
		s.LegacyVersion = versions[0]
	} else {
		s.LegacyVersions = versions
	}
}

type packStateDeclaration struct {
	InstalledPackID, BindingID string
	OnceEpoch                  int
	State, SchemaPatches       json.RawMessage `json:",omitempty"`
	EventRules                 json.RawMessage `json:",omitempty"`
}

func (s packStateSnapshot) configID() string {
	s.LegacyCheck = ""
	return fmt.Sprintf("go-state-v1-%x", sha256.Sum256(encoded(s)))
}

func (s packStateSnapshot) declaresState() bool {
	return slices.ContainsFunc(s.Bindings, func(row packStateDeclaration) bool {
		return row.State != nil || row.SchemaPatches != nil
	})
}

// A nil result leaves card-only state in charge. After disabling the last
// state source, a branch with history still needs a configuration to adopt.
func composePackStateConfig(card fields, packs directorPacks, sources []packDefinitionSource, fallback bool) *packStateConfig {
	active := activePackRules(packs, sources)
	var snapshot packStateSnapshot
	story := storyJSON(card["story"])
	var replaced, events bool
	director, _ := storyJSON(card["director"]).(storyObject)
	_, hostRegistry := director["eventRules"]
	eventConflict := hostRegistry || card["director"] != nil && director == nil
	blocked := director["secretSlots"] != nil || director["eventRules"] != nil
	for _, source := range sources {
		p, ok := active[source.bindingID]
		if !ok {
			continue
		}
		own, _ := source.manifest["dshgo"].(storyObject)
		if value, present := own["story"]; present {
			story, replaced = value, true
		}
		options, _ := own["director"].(storyObject)
		// A later null can clear the story, never another source's secrets.
		if source.protected() || !storyVersionOne(storyDefault(own, "v", 1)) {
			blocked = true
		}
		// An untargeted event is an inert effect. Only an explicit reference
		// at a handler-bearing position needs the event registry.
		references := packRows(source.manifest["references"])
		if _, defined := own["director"]; len(references) > 0 || defined && options == nil {
			eventConflict = true
		}
		for _, ref := range references {
			path, _ := stateTokens(ref["pointer"])
			if packReferencePosition(own, path) == "event" {
				blocked = true
			}
		}
		row := packStateDeclaration{InstalledPackID: p.installedPackID, BindingID: p.bindingID, OnceEpoch: p.onceEpoch}
		if raw, defined := options["eventRules"]; defined {
			if raw == nil {
				eventConflict = true
			} else {
				events = true
				row.EventRules = encoded(raw)
			}
		}
		if state, present := own["state"]; present {
			row.State = encoded(state)
		}
		if patches, _ := source.manifest["schemaPatches"].([]any); len(patches) != 0 {
			row.SchemaPatches = encoded(patches)
		}
		// A binding without current rules can still own a pending prompt.
		snapshot.Bindings = append(snapshot.Bindings, row)
	}
	// A story-only binding can still evaluate the host's state.
	declared := snapshot.declaresState() || replaced && cardStateDefinition(card) != nil
	if !declared && !fallback {
		return nil
	}
	if events && (!declared || eventConflict || card["story"] != nil || replaced) {
		blocked = true
	}
	if blocked || card["storyVersion"] != nil && !storyVersionOne(storyJSON(card["storyVersion"])) {
		return &packStateConfig{fallback: !declared}
	}
	if raw := card["stateDefinition"]; raw != nil {
		snapshot.Host = encoded(storyJSON(raw))
	}
	if story != nil {
		snapshot.Story = encoded(story)
	}
	snapshot.Sources = packs.digest()
	cfg := snapshot.compile(snapshot.configID())
	cfg.fallback = !declared
	return cfg
}

// Compile exactly the bytes that can be recovered from the private tree.
// In particular, no live catalog lookup can replace an old source or epoch.
func (s packStateSnapshot) compile(id string) *packStateConfig {
	cfg := &packStateConfig{fallback: !s.declaresState()}
	if s.Story != nil {
		cfg.story = parsePackStory(s.Story)
		if cfg.story == nil || storyInvalid(cfg.story.issues) {
			return cfg
		}
	}
	host := storyObject{}
	if s.Host != nil {
		host["state"] = storyJSON(s.Host)
	}
	active := make(packRuleSources, len(s.Bindings))
	sources := make([]packDefinitionSource, 0, len(s.Bindings))
	for _, row := range s.Bindings {
		binding := row.BindingID
		if _, duplicate := active[binding]; duplicate || binding == "" || row.InstalledPackID == "" || row.OnceEpoch < 0 {
			return cfg
		}
		active[binding] = packExecutionSource{row.InstalledPackID, binding, row.OnceEpoch}
		manifest := storyObject{}
		if row.State != nil {
			manifest["dshgo"] = storyObject{"state": storyJSON(row.State)}
		}
		if row.SchemaPatches != nil {
			patches, _ := storyJSON(row.SchemaPatches).([]any)
			if len(patches) == 0 {
				return cfg
			}
			manifest["schemaPatches"] = patches
		}
		sources = append(sources, packDefinitionSource{binding, manifest})
	}
	cfg.composition = composePackState(host, sources)
	if cfg.composition.eligible && cfg.composition.executable {
		if slices.ContainsFunc(s.Bindings, func(b packStateDeclaration) bool { return b.EventRules != nil }) {
			cfg.events = s.compileStateEvents(cfg.composition, active)
			if cfg.events == nil {
				return cfg
			}
		}
		cfg.id, cfg.active, cfg.snapshot = id, active, s
	}
	return cfg
}

func (cfg *packStateConfig) adopt(t tree, saved fields) {
	if cfg == nil || cfg.id == "" {
		return
	}
	if t[0].PackStates == nil {
		t[0].PackStates = map[string]packStateSnapshot{}
	}
	t[0].PackStates[cfg.id] = cfg.snapshot
	saved[packConfigKey] = encoded(cfg.id)
}

func (t tree) savedPackState(leaf int) (*packStateConfig, bool) {
	saved := t.storyState(leaf)
	raw := saved[packConfigKey]
	if raw == nil {
		return nil, true
	}
	var id string
	if json.Unmarshal(raw, &id) != nil {
		return nil, false
	}
	snapshot, found := t[0].PackStates[id]
	if !found {
		return nil, false
	}
	legacy := snapshot.LegacyCheck != ""
	if legacy {
		if fmt.Sprintf("%x", snapshot.Sources) != id || snapshot.configID() != snapshot.LegacyCheck ||
			t.protectedBranch(leaf) {
			return nil, false
		}
	} else if snapshot.configID() != id {
		return nil, false
	}
	cfg := snapshot.compile(id)
	if cfg.id == "" || legacy && (!cfg.permits(nil, saved, false) || !cfg.validLegacyLedgers(saved)) {
		return nil, false
	}
	return cfg, true
}
