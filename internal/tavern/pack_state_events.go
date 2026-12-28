package tavern

// A single root patch owns the value, ordinary rules and event declarations.
// Recompile all three from one private state snapshot on every branch read.
func (s packStateSnapshot) eventOwner() *packStateDeclaration {
	if s.Host != nil || s.Story != nil || s.LegacyCheck != "" {
		return nil
	}
	var row *packStateDeclaration
	for _, b := range s.Bindings {
		if b.State == nil && b.SchemaPatches == nil && b.EventRules == nil {
			continue
		}
		if row != nil {
			return nil
		}
		row = &b
	}
	if row == nil {
		return nil
	}
	patches := packRows(storyJSON(row.SchemaPatches))
	if len(patches) != 1 || patches[0]["path"] != "" {
		return nil
	}
	own, _ := storyJSON(row.State).(storyObject)
	if schema, declared := own["schema"]; declared && !stateEqual(schema, patches[0]["node"]) {
		return nil
	}
	return row
}

func (s packStateSnapshot) compileStateEvents(state packStateComposition, row packStateDeclaration, source packExecutionSource) *packEventComposition {
	if s.eventOwner() == nil || !ordinaryEventState(state.root) {
		return nil
	}
	d := parseEventDefinition(storyJSON(row.EventRules), 1)
	if !d.executable || len(d.handlers) == 0 {
		return nil
	}
	c := packEventComposition{present: true, root: state.root, hostState: state.state.(storyObject)}
	c.issues = packCodes(c.issues, d.issues)
	c.addPackHandlers(d, source, map[string]bool{"group.speaker": true})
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
	a, b := previous.snapshot.eventOwner(), cfg.snapshot.eventOwner()
	if a == nil || b == nil || a.BindingID != b.BindingID || a.InstalledPackID != b.InstalledPackID || a.OnceEpoch > b.OnceEpoch {
		return false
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
