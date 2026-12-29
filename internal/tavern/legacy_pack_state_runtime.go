package tavern

// Validate each physical branch after the installation IDs have been remapped.
// A sibling with the same configuration cannot attest to this branch's once
// records. In particular no saved prompt or other effect is adopted here.
func (cfg *packStateConfig) validLegacyLedgers(t tree, leaf int, saved fields) bool {
	c := packEventComposition{hostState: cfg.definition(), root: cfg.composition.root, story: cfg.story}
	if !c.validHostValue(saved) {
		return false
	}
	type identity struct{ binding, key string }
	once := map[identity]bool{}
	for _, rule := range cfg.composition.rules {
		if rule.once {
			key := rule.localID
			if rule.bindingID == "" {
				key = rule.key
			}
			once[identity{rule.bindingID, key}] = true
		}
	}
	valid := func(binding string, raw any) bool {
		items, _ := raw.([]any)
		for _, item := range items {
			key, ok := item.(string)
			id := identity{binding, key}
			if !ok || !once[id] {
				return false
			}
			delete(once, id)
		}
		return len(items) > 0
	}
	if raw := saved["dshgoStateRuntime"]; raw != nil {
		row, _ := storyJSON(raw).(storyObject)
		if len(row) != 2 || !storyVersionOne(row["version"]) || !valid("", row["firedRules"]) {
			return false
		}
	}
	if raw := saved[packRuntimeKey]; raw != nil {
		ledger, _ := storyJSON(raw).(storyObject)
		rows, _ := ledger["bindings"].(storyObject)
		if len(ledger) != 2 || !storyVersionOne(ledger["v"]) || len(rows) == 0 {
			return false
		}
		hasQueue := false
		for id, raw := range rows {
			source, ok := cfg.active[id]
			row, _ := raw.(storyObject)
			epoch, integer := stateNativeInt(row["onceEpoch"])
			if !ok || !integer || row["installedPackId"] != source.installedPackID || epoch != int64(source.onceEpoch) {
				return false
			}
			keys := 2
			if rules, present := row["rules"]; present {
				keys++
				if !valid(id, rules) {
					return false
				}
			}
			if events, present := row["events"]; present {
				keys++
				if !cfg.validLegacyEvents(rows, source) {
					return false
				}
				pending, _ := events.(storyObject)["pendingPrompts"].([]any)
				hasQueue = hasQueue || len(pending) != 0
			}
			if keys == 2 || len(row) != keys {
				return false
			}
		}
		if hasQueue && !t.verifiedLegacyQueue(leaf, cfg.snapshot.LegacyCheck, raw) {
			return false
		}
	}
	return true
}
