package tavern

import (
	"fmt"
	"slices"
)

type packEventHandler struct {
	eventHandler
	source   packExecutionSource
	wireName string
}

type packEventComposition struct {
	native        *packStateConfig
	hostStory     storyObject
	story         *storyDefinition
	storyFromPack bool
	hostEvents    storyObject
	legacy        eventDefinition
	hostState     storyObject
	root          *stateSchema
	stateGrant    string
	promptGrant   string
	present       bool
	handlers      []packEventHandler
	issues        []string
}

func (c *packEventComposition) issue(code string) {
	if !slices.Contains(c.issues, code) {
		c.issues = append(c.issues, code)
	}
}

func (c *packEventComposition) reject(code string) {
	c.handlers = nil
	c.issue(code)
}

// A story replaces the entire earlier chapter declaration. Registries
// still accumulate from every eligible source, including a shadowed one.
func eventStoryBinding(active packRuleSources, sources []packDefinitionSource) string {
	for _, src := range slices.Backward(sources) {
		if _, ok := active[src.bindingID]; !ok {
			continue
		}
		own, _ := src.manifest["dshgo"].(storyObject)
		if _, present := own["story"]; present {
			return src.bindingID
		}
	}
	return ""
}

// Call with the host's original dshgo and its global, host and chat bindings
// in declaration order. A wire name selects a local target, never a grant.
func composePackEvents(card storyObject, packs directorPacks, sources []packDefinitionSource) packEventComposition {
	var c packEventComposition
	active := activePackRules(packs, sources)
	for _, source := range sources {
		own, _ := source.manifest["dshgo"].(storyObject)
		director, _ := own["director"].(storyObject)
		_, declared := director["eventRules"]
		if _, ok := active[source.bindingID]; ok && declared {
			c.present = true
			break
		}
	}
	if !c.present {
		return c
	}
	for _, snapshot := range packs {
		for _, b := range snapshot.Bindings {
			if _, ok := active[b.BindingID]; !ok && b.Enabled && !b.Removed {
				c.issue("gameplay_state_unavailable")
			}
		}
	}
	// Legacy handlers retain their own authorization and consumption domain.
	if code := packEventCarrierIssue(card, true); code != "" {
		c.issue(code)
	}
	if raw := card["story"]; raw != nil {
		c.story = parsePackStory(encoded(raw))
		if storyInvalid(c.story.issues) {
			c.issue("not_composed")
		}
		c.hostStory, _ = raw.(storyObject)
	}
	if raw, declared := card["state"]; declared {
		c.hostState, _ = raw.(storyObject)
		var compiler stateSchemaCompiler
		c.root = compiler.compile(c.hostState["schema"], "/schema", 0)
		if compiler.limit != nil || !ordinaryEventState(c.root) {
			c.issue("not_composed")
		}
	}
	if len(c.issues) != 0 {
		return c
	}
	count := 0
	reserved := map[string]bool{"group.speaker": true}
	director, _ := card["director"].(storyObject)
	// Preview the same root declaration that will be frozen on the branch.
	if _, cardEvents := director["eventRules"]; !cardEvents {
		host := fields{}
		if c.hostState != nil {
			host["stateDefinition"] = encoded(c.hostState)
		}
		if c.hostStory != nil {
			host["story"] = encoded(c.hostStory)
		}
		if native := composePackStateConfig(host, packs, sources, false).nativeEvents(); native != nil {
			return native.composition
		}
	}
	if raw, declared := director["eventRules"]; declared {
		c.legacy = parseEventDefinition(raw, storyDefault(card, "v", 1))
		if !c.legacy.executable {
			c.issue("not_composed")
			return c
		}
		c.hostEvents = raw.(storyObject)
		rules := c.hostEvents["rules"].([]any)
		count = len(rules)
		// Even an invalid card slot reserves its literal name. A proposal
		// for it must never become an alias for an unrelated pack action.
		for _, item := range rules {
			rule, _ := item.(storyObject)
			if name, ok := rule["name"].(string); ok {
				reserved[name] = true
			}
		}
	}
	storyBinding := eventStoryBinding(active, sources)
	for _, source := range sources {
		identity, ok := active[source.bindingID]
		if !ok {
			continue
		}
		own, _ := source.manifest["dshgo"].(storyObject)
		if code := packEventCarrierIssue(own, false); code != "" {
			c.reject(code)
			return c
		}
		if patches, _ := source.manifest["schemaPatches"].([]any); len(patches) != 0 {
			c.reject("not_composed")
			return c
		}
		for _, ref := range packRows(source.manifest["references"]) {
			path, _ := stateTokens(ref["pointer"])
			if packReferencePosition(own, path) == "event" {
				c.reject("unsupported_reference")
				return c
			}
		}
		director, _ := own["director"].(storyObject)
		raw, declared := director["eventRules"]
		if source.bindingID == storyBinding {
			story := own["story"]
			if story == nil || c.story != nil || c.legacy.defined || c.hostState != nil {
				c.reject("not_composed")
				return c
			}
			c.story = parsePackStory(encoded(story))
			if storyInvalid(c.story.issues) || len(c.story.acts) == 0 {
				c.reject("not_composed")
				return c
			}
			c.storyFromPack = true
		}
		if !declared {
			continue
		}
		if !c.addPackRegistry(raw, identity, reserved, &count) {
			return c
		}
	}
	return c
}

func (c *packEventComposition) addPackRegistry(raw any, identity packExecutionSource, reserved map[string]bool, count *int) bool {
	registry, _ := raw.(storyObject)
	rules, _ := registry["rules"].([]any)
	*count += len(rules)
	if *count > 256 {
		c.reject("event_rules_composition_limit")
		return false
	}
	d := parseEventDefinition(raw, 1)
	c.issues = packCodes(c.issues, d.issues)
	if !d.executable {
		if !d.defined {
			c.issue("card_events_shape")
		}
		c.handlers = nil
		return false
	}
	wires := map[string]string{}
	for _, h := range d.handlers {
		if code := packEventHandlerIssue(h, c.hostState != nil); code != "" {
			c.issue(code)
			continue
		}
		wire := wires[h.name]
		if wire == "" {
			stem := fmt.Sprintf("dshgo.pack.event:%x", legacyConfigDigest(storyObject{"source": identity.identity(), "name": h.name}))
			wire = stem
			for suffix := 1; reserved[wire]; suffix++ {
				wire = fmt.Sprintf("%s:%d", stem, suffix)
			}
			reserved[wire], wires[h.name] = true, wire
		}
		c.handlers = append(c.handlers, packEventHandler{h, identity, wire})
	}
	return true
}

func packEventCarrierIssue(own storyObject, host bool) string {
	if !storyVersionOne(storyDefault(own, "v", 1)) {
		return "dshgo_source_version"
	}
	director, _ := own["director"].(storyObject)
	if _, declared := own["director"]; declared && director == nil {
		return "director_source_shape"
	}
	if director["secretSlots"] != nil {
		return "state-protected"
	}
	if _, state := own["state"]; state && !host {
		return "not_composed"
	}
	return ""
}

// Effects-only conditions see a present null root in Dart. Never evaluate
// against unrelated message variables, nor partially accept mixed actions.
func packEventHandlerIssue(h eventHandler, state bool) string {
	if len(h.actions) == 0 || slices.ContainsFunc(h.actions, func(raw any) bool {
		kind := raw.(storyObject)["type"]
		return kind != "notice" && kind != "unlock" && kind != "prompt" && !(state && kind == "state")
	}) {
		return "card_event_action"
	}
	if state {
		// Guards read the result of the ordinary rules, never the pre-turn value.
		return ""
	}
	value, issues := evaluateStoryExpression(h.when, nil)
	if len(issues) > 0 || !storyTruthy(value) {
		return "card_event_guard"
	}
	for _, expectation := range h.expect {
		actual, exists := stateLookup(nil, expectation.path)
		if exists != expectation.exists || exists && !stateEqual(actual, expectation.value) {
			return "card_event_guard"
		}
	}
	return ""
}
