package tavern

// Validate each physical branch after the installation IDs have been remapped.
// A sibling with the same configuration cannot attest to this branch's once
// records. In particular no saved prompt or other effect is adopted here.
func (cfg *packStateConfig) validLegacyLedgers(saved fields) bool {
	vars, _ := storyJSON(saved["messageVariables"]).(storyObject)
	value, exists := vars["dshgo"]
	visible, public := publicState(cfg.composition.root, value)
	if !exists || !public || !stateEqual(value, visible) {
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
		for id, raw := range rows {
			source, ok := cfg.active[id]
			row, _ := raw.(storyObject)
			epoch, integer := stateNativeInt(row["onceEpoch"])
			if !ok || !integer || len(row) != 3 || row["installedPackId"] != source.installedPackID ||
				epoch != int64(source.onceEpoch) || !valid(id, row["rules"]) {
				return false
			}
		}
	}
	return true
}
