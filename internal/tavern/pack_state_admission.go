package tavern

import "encoding/json"

func (t tree) currentPackState(card fields, packs directorPacks, sources []packDefinitionSource) *packStateConfig {
	cfg := composePackStateConfig(card, packs, sources, len(t[0].PackStates) > 0)
	if cfg == nil || cfg.id == "" {
		return cfg
	}
	for _, scope := range packs {
		for _, b := range scope.Bindings {
			if b.Enabled && !b.Removed {
				if _, ok := cfg.active[b.BindingID]; !ok {
					return &packStateConfig{fallback: cfg.fallback}
				}
				cfg.versions = append(cfg.versions, b.PackRef.PackVersion)
			}
		}
	}
	return cfg
}

func (cfg *packStateConfig) onBranch(t tree, saved fields) *packStateConfig {
	if cfg != nil && cfg.fallback {
		var id string
		if json.Unmarshal(saved[packConfigKey], &id) != nil {
			return nil
		}
		if _, ok := t[0].PackStates[id]; !ok {
			return nil
		}
	}
	return cfg
}

func (cfg *packStateConfig) definition() storyObject {
	return cfg.composition.state.(storyObject)
}

// A prospective definition can adopt a saved value only as it stands. Never
// insert new defaults or coerce a previous version's value to fit a new one.
func (cfg *packStateConfig) permits(previous *packStateConfig, saved fields, initializing bool) bool {
	if cfg.id == "" || saved[eventKey] != nil || saved[storyKey] != nil && cfg.story == nil || !validStoryLedger(saved["dshgoStateRuntime"]) {
		return false
	}
	// A Dart snapshot is evidence of a value, never an activation grant.
	// Require the exact remapped source, epoch, version and definition for
	// its first local adoption. Host and binding revisions use a new domain.
	if previous != nil && previous.snapshot.LegacyCheck != "" {
		current := cfg.snapshot
		current.Sources = previous.snapshot.Sources
		current.bindLegacyVersions(cfg.versions)
		if current.configID() != previous.snapshot.LegacyCheck {
			return false
		}
	}
	vars, ok := storyJSON(saved["messageVariables"]).(storyObject)
	if !ok && saved["messageVariables"] != nil {
		return false
	}
	value, exists := vars["dshgo"]
	if cfg.events != nil || previous != nil && previous.events != nil {
		if previous == nil {
			if saved[packConfigKey] != nil || saved[packRuntimeKey] != nil {
				return false
			}
			if !exists {
				return initializing && saved["dshgoStateRuntime"] == nil
			}
			// A plain host branch can own a public value and its own
			// ordinary prompts, never a queue attributed to a new binding.
			ledger, _ := storyJSON(saved["dshgoStateRuntime"]).(storyObject)
			for _, prompt := range packRows(ledger["pendingPrompts"]) {
				if raw, exists := prompt["executionSource"]; exists {
					source, _ := raw.(storyObject)
					if source["kind"] != "legacy" {
						return false
					}
				}
			}
			// Without a saved pack configuration only the original card
			// can attest an existing value. A child field needs its own owner.
			return cfg.snapshot.Host != nil && len(cfg.snapshot.eventOwners(cfg.composition)) == 1 && cfg.events.validHostValue(saved)
		}
		return cfg.sameEventState(previous, saved)
	}
	if !exists {
		return initializing && saved[packConfigKey] == nil
	}
	return len(stateValidate(cfg.composition.root, value)) == 0
}
