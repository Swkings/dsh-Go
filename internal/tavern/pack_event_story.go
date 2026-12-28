package tavern

func (cfg *packEventConfig) storyConfig() *packStoryConfig {
	return &packStoryConfig{id: cfg.snapshot.configID(), story: cfg.composition.story, events: cfg}
}

func sameEventStory(a, b *storyDefinition) bool {
	return a == nil && b == nil || a != nil && b != nil && a.fingerprint == b.fingerprint
}

// An independently bound story may precede the event binding. It supplies
// progress only, never an event capability or permission to use state.
func (c packEventComposition) acceptsStoryHistory(t tree, leaf int) bool {
	if !c.storyFromPack || !t.acceptsPackStory(leaf) {
		return false
	}
	previous, ok := t.savedPackStory(leaf)
	return ok && previous != nil && previous.events == nil && sameEventStory(c.story, previous.story)
}

func (c packEventComposition) acceptsEventHistory(t tree, leaf int, saved fields) bool {
	if c.native != nil {
		previous, ok := t.savedPackState(leaf)
		return ok && c.native.permits(previous, saved, false)
	}
	if saved[packConfigKey] == nil {
		return true
	}
	previous, ok := t.savedPackEvents(leaf)
	if !ok {
		return c.acceptsStoryHistory(t, leaf)
	}
	if previous.native != nil || !stateEqual(previous.hostState, c.hostState) || previous.legacy.fingerprint != c.legacy.fingerprint {
		return false
	}
	// Binding the first stateless story after local events is symmetric
	// with adding events to an existing story. Never adopt orphan progress.
	if c.storyFromPack && previous.story == nil {
		return saved[storyKey] == nil
	}
	return previous.storyFromPack == c.storyFromPack && sameEventStory(previous.story, c.story)
}
