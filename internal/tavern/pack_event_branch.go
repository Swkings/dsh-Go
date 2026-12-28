package tavern

// cardDefinitions returns nil for both a missing and an invalid extension.
// Only absence is an eligible host for a pack-only event registry.
func (c *packEventComposition) checkHost(data, own fields) {
	if c.native != nil {
		card, _ := storyJSON(encoded(own)).(storyObject)
		if issue := packEventCarrierIssue(card, true); issue != "" {
			c.reject(issue)
		}
	}
	if !c.present || own != nil {
		return
	}
	extensions, _ := storyJSON(data["extensions"]).(storyObject)
	if _, present := extensions["dshgo"]; present {
		c.reject("dshgo_source_shape")
	}
}

// Check only the selected branch. A missing historical definition cannot
// be authorized by a new binding with a matching local name.
func (c *packEventComposition) checkBranch(doc tree, leaf int, protected bool) {
	if len(c.handlers) == 0 {
		return
	}
	if protected || doc.protectedBranch(leaf) {
		c.reject("state-protected")
		return
	}
	saved := doc.storyState(leaf)
	if !c.acceptsEventHistory(doc, leaf, saved) {
		c.reject("gameplay_state_unavailable")
		return
	}
	c.checkEventState(saved, false)
}

func (c *packEventComposition) checkEventState(saved fields, historical bool) {
	if !c.validHostValue(saved) {
		c.reject("gameplay_state_unavailable")
		return
	}
	raw := saved[packRuntimeKey]
	if raw == nil {
		// Pack state can be initialized on a greeting before any event runs.
		if c.native == nil && (c.hostState != nil || c.legacy.defined) && saved[packConfigKey] != nil {
			c.reject("pack_runtime_shape")
		}
		return
	}
	root, _ := storyJSON(raw).(storyObject)
	bindings, _ := root["bindings"].(storyObject)
	if !storyVersionOne(root["v"]) || bindings == nil {
		c.reject("pack_runtime_shape")
		return
	}
	// A bad domain disables its own binding only. Count available registry
	// entries, independent of which proposals have already been consumed.
	handlers := c.handlers
	c.handlers = nil
	var previous packExecutionSource
	var issue string
	for _, h := range handlers {
		if h.source != previous {
			previous = h.source
			issue = packEventLedgerIssue(bindings, h.source)
			if historical && issue == "pack_runtime_identity" && worldResetEvents(bindings, h.source) {
				issue = ""
			}
			if issue != "" {
				c.issue(issue)
			}
		}
		if issue == "" {
			c.handlers = append(c.handlers, h)
		}
	}
}

// After resetOnce, the first world hit can advance the ledger even without
// a director plan. It clears the old event domain but keeps the last event
// snapshot. Only history may read that as zero consumption.
func worldResetEvents(bindings storyObject, source packExecutionSource) bool {
	row, _ := bindings[source.bindingID].(storyObject)
	epoch, ok := stateNativeInt(row["onceEpoch"])
	world, _ := row["worldInfo"].(storyObject)
	entries, _ := world["entries"].(storyObject)
	_, events := row["events"]
	_, rules := row["rules"]
	return ok && epoch > int64(source.onceEpoch) && row["installedPackId"] == source.installedPackID &&
		len(entries) > 0 && !events && !rules
}

func packEventLedgerIssue(bindings storyObject, source packExecutionSource) string {
	raw, present := bindings[source.bindingID]
	if !present {
		return ""
	}
	row, _ := raw.(storyObject)
	epoch, valid := stateNativeInt(row["onceEpoch"])
	if row["installedPackId"] != source.installedPackID || !valid || epoch < 0 || epoch > int64(source.onceEpoch) {
		return "pack_runtime_identity"
	}
	raw, present = row["events"]
	if epoch < int64(source.onceEpoch) || !present {
		return ""
	}
	events, ok := raw.(storyObject)
	if !ok {
		return "pack_runtime_events"
	}
	// Only the once field has a different name in the pack domain.
	projected := storyObject{"version": 1}
	for _, key := range []string{"consumed", "pendingPrompts", "once"} {
		if v, present := events[key]; present {
			if key == "once" {
				key = "firedHandlers"
			}
			projected[key] = v
		}
	}
	if eventRuntimeIssue(projected) != nil {
		return "pack_runtime_events"
	}
	return ""
}
