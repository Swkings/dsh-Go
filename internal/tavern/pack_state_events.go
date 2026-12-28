package tavern

// The card or one binding owns the complete public root. Other bindings
// may append rules, never replace a field, its visibility or its defaults.
func (s packStateSnapshot) eventOwner() (string, bool) {
	var owner string
	if s.Story != nil || s.LegacyCheck != "" {
		return owner, false
	}
	present := s.Host != nil
	for _, row := range s.Bindings {
		own, _ := storyJSON(row.State).(storyObject)
		if row.SchemaPatches == nil {
			for key := range own {
				if key != "rules" {
					return owner, false
				}
			}
			continue
		}
		patches := packRows(storyJSON(row.SchemaPatches))
		if present || len(patches) != 1 || patches[0]["path"] != "" {
			return owner, false
		}
		if schema, declared := own["schema"]; declared && !stateEqual(schema, patches[0]["node"]) {
			return owner, false
		}
		present = true
		owner = row.BindingID
	}
	return owner, present
}

func (s packStateSnapshot) compileStateEvents(state packStateComposition, active packRuleSources) *packEventComposition {
	if _, ok := s.eventOwner(); !ok || !ordinaryEventState(state.root) {
		return nil
	}
	c := packEventComposition{present: true, root: state.root, hostState: state.state.(storyObject)}
	count := 0
	reserved := map[string]bool{"group.speaker": true}
	for _, row := range s.Bindings {
		if row.EventRules != nil && !c.addPackRegistry(storyJSON(row.EventRules), active[row.BindingID], reserved, &count) {
			return nil
		}
	}
	if len(c.handlers) == 0 {
		return nil
	}
	return &c
}

func (cfg *packStateConfig) nativeEvents() *packEventConfig {
	if cfg == nil || cfg.events == nil {
		return nil
	}
	c := *cfg.events
	c.native = cfg
	return &packEventConfig{composition: c}
}

func (cfg *packEventConfig) configID() string {
	if cfg.composition.native != nil {
		return cfg.composition.native.id
	}
	return cfg.snapshot.configID()
}

// Compatible versions may retain the value. A different binding, a hidden
// predecessor or a portable value without its original source cannot.
func (cfg *packStateConfig) sameEventState(previous *packStateConfig, saved fields) bool {
	a, before := previous.snapshot.eventOwner()
	b, after := cfg.snapshot.eventOwner()
	if !before || !after || a != b || !stateEqual(storyJSON(previous.snapshot.Host), storyJSON(cfg.snapshot.Host)) {
		return false
	}
	for id, prior := range previous.active {
		if next, ok := cfg.active[id]; ok && (prior.installedPackID != next.installedPackID || prior.onceEpoch > next.onceEpoch) {
			return false
		}
	}
	for _, candidate := range []*packStateConfig{previous, cfg} {
		if !ordinaryEventState(candidate.composition.root) {
			return false
		}
		c := packEventComposition{hostState: candidate.definition(), root: candidate.composition.root}
		if !c.validHostValue(saved) {
			return false
		}
	}
	return true
}
