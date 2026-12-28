package tavern

func legacyStateOnly(own storyObject, pack bool) bool {
	if own == nil || !storyVersionOne(storyDefault(own, "v", 1)) {
		return false
	}
	for key, value := range own {
		if key == "v" {
			continue
		}
		block, ok := value.(storyObject)
		if pack && key == "director" && len(block) == 1 && block["eventRules"] != nil {
			continue
		}
		if key != "state" || !ok {
			return false
		}
	}
	return true
}

func (c legacyIdentity) matchesStateHost(id string, source, extensions storyObject) bool {
	x := c.identity
	cards, _ := x["cards"].(storyObject)
	card, _ := cards[id].(storyObject)
	saved, _ := card["extensions"].(storyObject)
	old, declared := saved["dshgo"]
	raw, present := extensions["dshgo"]
	host, _ := raw.(storyObject)
	return len(cards) == 1 && card["present"] == true && stateEqual(x["rosterCharacterIds"], []any{}) &&
		stateEqual(x["conflicts"], []any{}) && stateEqual(c.mapping, []any{}) &&
		source["kind"] == "card" && source["characterId"] == id && stateEqual(source["roles"], []any{"host"}) &&
		declared == present && source["rawPresent"] == present && stateEqual(raw, old) && stateEqual(source["raw"], raw) &&
		(!present || legacyStateOnly(host, false))
}

// Dart records both the effective value and the owner of each field and
// rule slot. Check both: equal-looking rules may have different once keys.
func (c legacyIdentity) matchesStateComposition(host storyObject, refs map[string]storyObject, cfg *packStateConfig) bool {
	actual := cfg.composition
	x := c.identity
	facts := legacyConfigFacts(x)
	state, events := facts["/state"], facts["/director/eventRules"]
	if len(actual.issues) != 0 || len(actual.conflicts) != 0 || !ordinaryEventState(actual.root) ||
		state["present"] != true || state["executable"] != true || state["compositionEligible"] != true ||
		events["compositionEligible"] != true ||
		!stateEqual(facts["/references"]["items"], []any{}) {
		return false
	}
	for _, path := range []string{"/story", "/director/secretSlots", "/director/every", "/tools", "/references", "/components/custom", "/dice/skills"} {
		if facts[path]["present"] != false {
			return false
		}
	}
	effective := storyObject{"state": actual.state}
	if !cfg.matchesLegacyRegistries(refs, events, effective) {
		return false
	}
	owners := map[string]storyObject{}
	for _, field := range legacyConfigRows(x["fieldSources"]) {
		path, _ := field["path"].(string)
		if path == "" || owners[path] != nil {
			return false
		}
		owners[path] = field
	}
	match := func(path, binding, sourcePath string) bool {
		field := owners[path]
		delete(owners, path)
		return stateEqual(field, storyObject{"path": path, "winner": refs[binding], "sourcePath": sourcePath, "shadowed": []any{}})
	}
	if version, explicit := host["v"]; explicit {
		if !match("/v", "", "/v") {
			return false
		}
		effective["v"] = version
	}
	for _, field := range actual.fields {
		if len(field.shadowed) != 0 || !match(field.path, field.bindingID, field.sourcePath) {
			return false
		}
	}
	rules := []any{}
	for _, rule := range actual.rules {
		fact := storyObject{"source": refs[rule.bindingID], "sourcePath": rule.sourcePath, "index": rule.index,
			"key": rule.key, "once": rule.once, "compositionEligible": rule.eligible}
		if rule.localID != "" {
			fact["localId"] = rule.localID
		}
		rules = append(rules, fact)
	}
	return len(owners) == 0 && stateEqual(effective, x["effective"]) && stateEqual(rules, state["rules"])
}
