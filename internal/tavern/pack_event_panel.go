package tavern

// History describes what actually ran on this branch. A later change to the
// active bindings can grant different handlers, but cannot relabel old effects.
func (t tree) packEventPanel(host hostGameplay, leaf int, saved fields) storyObject {
	previous, verified := t.savedPackEvents(leaf)
	if previous == nil && host.events == nil {
		return nil
	}
	if host.card == nil || host.story != nil && host.story.protected || t.protectedBranch(leaf) {
		return storyObject{"pack": true, "valid": false, "executable": false, "issues": []string{"director_protected"}}
	}
	if !verified && (host.events == nil || !host.events.composition.acceptsEventHistory(t, leaf, saved)) {
		return storyObject{"pack": true, "valid": false, "executable": false, "issues": []string{"gameplay_state_unavailable"}}
	}
	active := host.events.admitted(t, leaf)
	view := active
	if previous != nil {
		previous.checkEventState(saved, true)
		view = *previous
		for _, code := range active.issues {
			view.issue(code)
		}
	}

	root, _ := storyJSON(saved[packRuntimeKey]).(storyObject)
	bindings, _ := root["bindings"].(storyObject)
	consumed, fired := 0, 0
	seen := map[packExecutionSource]bool{}
	for _, h := range view.handlers {
		if seen[h.source] {
			continue
		}
		seen[h.source] = true
		domain := readPackEventDomain(bindings, h.source)
		consumed += len(domain.consumed)
		fired += len(domain.fired)
	}
	valid := len(view.handlers) > 0
	result := storyObject{"pack": true, "valid": valid, "executable": len(active.handlers) > 0,
		"handlers": len(active.handlers), "consumed": consumed, "fired": fired, "pending": len(host.events.pendingPrompts(active, t, leaf, saved))}
	t[leaf].eventSummary(result, valid && previous != nil, nil, view.issues)
	return result
}
