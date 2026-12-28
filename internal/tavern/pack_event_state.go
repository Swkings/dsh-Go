package tavern

// A condition can reveal a value even through a literal notification.
// Do not expose hidden or unsupported subtrees to a bound event registry.
func ordinaryEventState(s *stateSchema) bool {
	if s == nil || s.blocked || s.hidden {
		return false
	}
	for _, child := range s.props {
		if !ordinaryEventState(child) {
			return false
		}
	}
	return s.items == nil || ordinaryEventState(s.items)
}

func (c packEventComposition) validHostValue(saved fields) bool {
	vars, _ := storyJSON(saved["messageVariables"]).(storyObject)
	if saved[storyKey] != nil || saved[eventKey] != nil || saved["messageVariables"] != nil && vars == nil {
		return false
	}
	value, exists := vars["dshgo"]
	if c.hostState == nil {
		return !exists && saved["dshgoStateRuntime"] == nil
	}
	if !exists || !validStoryLedger(saved["dshgoStateRuntime"]) || len(stateValidate(c.root, value)) != 0 {
		return false
	}
	public, ok := publicState(c.root, value)
	return ok && stateEqual(public, value)
}

// Disabling an event binding must leave the card's own state editable.
// Only a private snapshot of this exact host can bridge its configuration ID.
func (t tree) eventHostState(leaf int, card, saved fields) bool {
	if saved[packConfigKey] == nil || storyJSON(card["story"]) != nil || cardEvents(card).defined {
		return false
	}
	c, ok := t.savedPackEvents(leaf)
	return ok && c != nil && c.hostState != nil && stateEqual(c.hostState, cardStateDefinition(card)) && c.validHostValue(saved)
}

func (cfg *packEventConfig) stateRegistry(t tree, leaf int) string {
	if cfg == nil || cfg.composition.hostState == nil || t[0].StateDisabled {
		return ""
	}
	return cfg.grantRegistry(cfg.onBranch(t, leaf))
}

func (cfg *packEventConfig) admitState(t tree, leaf int) packEventComposition {
	c := cfg.onBranch(t, leaf)
	if c.hostState == nil || len(c.handlers) == 0 {
		return c
	}
	grant := t[0].PackStateGrant
	if t[0].StateDisabled || grant == nil || grant.ID == "" || grant.Registry == "" || grant.Registry != cfg.grantRegistry(c) {
		c.reject("director_pack_state_disabled")
		return c
	}
	c.stateGrant = grant.ID
	return c
}
