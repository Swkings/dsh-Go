package tavern

// Version and binding order can change without resetting once consumption.
type packExecutionSource struct {
	installedPackID, bindingID string
	onceEpoch                  int
}

type packRuleSources map[string]packExecutionSource

type packRuleOwner struct {
	packExecutionSource
	localID string
}

func (p packExecutionSource) identity() storyObject {
	return storyObject{"kind": "pack", "installedPackId": p.installedPackID, "bindingId": p.bindingID, "onceEpoch": p.onceEpoch}
}

func (p *packRuleOwner) mark(row storyObject) {
	row["executionSource"], row["localId"] = p.identity(), p.localID
}

// A prompt can outlive its rule declaration. Keep every admitted definition
// source, including one whose current version no longer declares any rules.
func activePackRules(packs directorPacks, sources []packDefinitionSource) packRuleSources {
	eligible := make(map[string]bool, len(sources))
	for _, source := range sources {
		eligible[source.bindingID] = true
	}
	active := make(packRuleSources, len(sources))
	for _, snapshot := range packs {
		fact := snapshot.fact()
		for _, b := range snapshot.Bindings {
			if eligible[b.BindingID] && fact.active(b) {
				active[b.BindingID] = packExecutionSource{b.PackRef.InstalledPackID, b.BindingID, b.OnceEpoch}
			}
		}
	}
	return active
}

func (s *stateSession) acceptsPrompt(row storyObject) bool {
	raw, present := row["executionSource"]
	source, _ := raw.(storyObject)
	if !present || source["kind"] == "legacy" {
		return true
	}
	id, _ := source["bindingId"].(string)
	installed, _ := source["installedPackId"].(string)
	epoch, ok := stateNativeInt(source["onceEpoch"])
	if source["kind"] != "pack" || id == "" || installed == "" || !ok || epoch < 0 {
		s.Issues = append(s.Issues, storyIssue("state_prompt_source", "/dshgoStateRuntime/pendingPrompts", "Unsupported saved prompt source."))
		return false
	}
	active, found := s.active[id]
	return found && active.installedPackID == installed && int64(active.onceEpoch) == epoch
}

func startPackStateSession(c packStateComposition, active packRuleSources, saved fields) *stateSession {
	vars, _ := storyJSON(saved["messageVariables"]).(storyObject)
	value, exists := vars["dshgo"]
	raw, hasRuntime := saved["dshgoStateRuntime"]
	s := newStateSession(value, exists, storyJSON(raw), hasRuntime)
	s.active, s.root = active, c.root
	if vars == nil && saved["messageVariables"] != nil {
		s.Issues = append(s.Issues, storyIssue("message-variables-shape", "/messageVariables", "Saved message variables are not an object."))
		s.readOnly = true
	}
	if !c.eligible || !c.executable {
		s.Issues = append(s.Issues, storyIssue("state_composition", "", "The admitted source composition is not eligible for execution."))
		s.readOnly = true
	}
	for _, issue := range c.issues {
		// Annotation paths may contain private author-supplied field names.
		s.Issues = append(s.Issues, storyObject{"code": issue.code})
	}
	for _, compiled := range c.rules {
		rule := compiled.stateRule
		if !compiled.eligible {
			s.Issues = append(s.Issues, storyIssue("rule_source_id", compiled.sourcePath, "A pack rule requires an explicit string id."))
			continue
		}
		if compiled.bindingID != "" {
			source, ok := active[compiled.bindingID]
			if !ok {
				continue
			}
			rule.pack = &packRuleOwner{source, compiled.localID}
		}
		s.rules = append(s.rules, rule)
	}
	if raw := saved[packRuntimeKey]; raw != nil {
		s.packRuntime, _ = storyJSON(raw).(storyObject)
	} else {
		s.packRuntime = storyObject{"v": 1, "bindings": storyObject{}}
	}
	definition, _ := c.state.(storyObject)
	return s.initialize(definition)
}

// World timers have already advanced on a private copy of this same branch.
// No rule has run yet. Read the candidate without mutating it on failure.
func (s *stateSession) adoptPackWorld(w *worldState) {
	if w != nil && w.packRuntime != nil && len(s.active) != 0 {
		s.packRuntime, _ = storyJSON(w.packRuntime).(storyObject)
	}
}

// Only once rules read their own consumption domain. Bad sibling or event
// ledgers must neither block them nor be silently repaired.
func (s *stateSession) packFired(rule *packRuleOwner) (bool, storyObject) {
	reject := func(code, path, message string) (bool, storyObject) {
		issue := storyIssue(code, "/dshgoPackRuntime"+path, message)
		issue["source"] = rule.identity()
		return false, issue
	}
	bindings, _ := s.packRuntime["bindings"].(storyObject)
	if !storyVersionOne(s.packRuntime["v"]) || bindings == nil {
		return reject("pack_runtime_shape", "", "Existing pack runtime requires v:1 and a bindings object.")
	}
	raw, present := bindings[rule.bindingID]
	if !present {
		return false, nil
	}
	row, _ := raw.(storyObject)
	epoch, ok := stateNativeInt(row["onceEpoch"])
	path := stateChild("/bindings", rule.bindingID)
	if row["installedPackId"] != rule.installedPackID || !ok || epoch < 0 || epoch > int64(rule.onceEpoch) {
		return reject("pack_runtime_identity", path, "The saved binding identity and epoch must match or precede this admitted source.")
	}
	if epoch < int64(rule.onceEpoch) {
		return false, nil
	}
	raw, present = row["rules"]
	if !present {
		return false, nil
	}
	ids, valid := raw.([]any)
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		key, ok := id.(string)
		if !ok || seen[key] {
			valid = false
			break
		}
		seen[key] = true
	}
	if !valid {
		return reject("pack_runtime_rules", path+"/rules", "The required saved pack consumption domain is malformed and is preserved.")
	}
	return seen[rule.localID], nil
}

func (s *stateSession) consumePackRule(rule *packRuleOwner) {
	row := packChild(s.packRuntime["bindings"].(storyObject), rule.bindingID)
	if epoch, ok := stateNativeInt(row["onceEpoch"]); !ok || epoch < int64(rule.onceEpoch) {
		// An epoch reset takes effect only after an accepted action.
		delete(row, "rules")
		delete(row, "events")
		delete(row, "worldInfo")
		row["installedPackId"], row["onceEpoch"] = rule.installedPackID, rule.onceEpoch
	}
	ids, _ := row["rules"].([]any)
	row["rules"] = append(ids, rule.localID)
}
