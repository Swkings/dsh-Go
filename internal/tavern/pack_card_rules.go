package tavern

import (
	"fmt"
	"slices"
)

// Export uses the effective declarations, never a branch snapshot. Reject a
// hidden predecessor too: replacing its schema can leave its init in place.
func privateExportSchema(raw any) bool {
	node, _ := raw.(storyObject)
	if hidden, ok := node["x-dsh-hidden"]; ok && hidden != false {
		return true
	}
	props, _ := node["properties"].(storyObject)
	for _, child := range props {
		if privateExportSchema(child) {
			return true
		}
	}
	return node["items"] != nil && privateExportSchema(node["items"])
}

// Defaults and enum members not used at startup still travel inside the
// schema. Unknown object members are not part of the public state view.
func publicExportDefaults(node *stateSchema) bool {
	visible := func(value any) bool {
		out, ok := publicState(node, value)
		return ok && stateEqual(out, value)
	}
	if value, exists := node.raw["default"]; exists && !visible(value) {
		return false
	}
	for _, value := range node.enum {
		if !visible(value) {
			return false
		}
	}
	for _, child := range node.props {
		if !publicExportDefaults(child) {
			return false
		}
	}
	return node.items == nil || publicExportDefaults(node.items)
}

func (p *cardExportPlan) projectRules(c packStateComposition, sources []packDefinitionSource, active map[string]composedPack, owners map[string]bool) error {
	changed, events := false, false
	_, declared := p.ext["dshgo"]
	host, _ := p.own["state"].(storyObject)
	if privateExportSchema(host["schema"]) {
		return errPackCardUnsupported
	}
	for _, s := range sources {
		decl, _ := s.manifest["dshgo"].(storyObject)
		declared = declared || decl != nil
		if state, ok := decl["state"].(storyObject); ok {
			changed = true
			if privateExportSchema(state["schema"]) {
				return errPackCardUnsupported
			}
		}
		for _, patch := range packRows(s.manifest["schemaPatches"]) {
			changed = true
			if privateExportSchema(patch["node"]) {
				return errPackCardUnsupported
			}
		}
		d, _ := decl["director"].(storyObject)
		if _, present := d["eventRules"]; present {
			events = true
		}
	}
	if (changed || events) && c.present {
		// The original exporter cannot create a dshgo carrier from a
		// schemaPatches array alone, even if the runtime could compile it.
		if !declared {
			return errPackCardUnsupported
		}
		if err := p.projectState(c, active, owners); err != nil {
			return err
		}
	}
	if events {
		return p.projectEvents(sources, active, owners)
	}
	return nil
}

func (p *cardExportPlan) projectState(c packStateComposition, active map[string]composedPack, owners map[string]bool) error {
	state, _ := c.state.(storyObject)
	rows, _ := state["rules"].([]any)
	if !c.executable || len(c.conflicts) > 0 || len(c.issues) > 0 || !ordinaryEventState(c.root) || !publicExportDefaults(c.root) || len(rows) != len(c.rules) {
		return errPackCardUnsupported
	}
	if init, specified := state["init"]; specified {
		if visible, ok := publicState(c.root, init); !ok || !stateEqual(init, visible) {
			return errPackCardUnsupported
		}
	}
	for _, field := range c.fields {
		if field.bindingID != "" {
			owners[field.bindingID] = true
		}
	}
	// Only source-local positions can resolve references; the display
	// index includes every preceding host and pack rule.
	for i, rule := range c.rules {
		if !rule.eligible {
			return errPackCardUnsupported
		}
		if rule.bindingID != "" {
			p.renameRule(rows[i].(storyObject), active[rule.bindingID], rule.sourcePath, false)
		}
	}
	session := startStateSession(state, nil, false, nil, false)
	public, ok := publicState(session.root, session.Value)
	if session.readOnly || !session.ValueExists || !ok || !stateEqual(public, session.Value) || len(session.rules) != len(rows) {
		return errPackCardUnsupported
	}
	for i, rule := range session.rules {
		key := c.rules[i].key
		if c.rules[i].bindingID != "" {
			key = "id:" + rows[i].(storyObject)["id"].(string)
		}
		if rule.key != key || rule.index != i {
			return errPackCardUnsupported
		}
	}
	p.own["state"] = state
	return nil
}

func (p *cardExportPlan) projectEvents(sources []packDefinitionSource, active map[string]composedPack, owners map[string]bool) error {
	director, _ := p.own["director"].(storyObject)
	if director == nil {
		director = storyObject{}
		p.own["director"] = director
	}
	registry := storyObject{"v": 1}
	rules := []any{}
	var expected []string
	for _, s := range append([]packDefinitionSource{{manifest: storyObject{"dshgo": p.own}}}, sources...) {
		decl, _ := s.manifest["dshgo"].(storyObject)
		d, _ := decl["director"].(storyObject)
		raw, present := d["eventRules"]
		if !present {
			continue
		}
		original, _ := raw.(storyObject)
		handlers, _ := original["rules"].([]any)
		def := parseEventDefinition(raw, storyDefault(decl, "v", 1))
		if !def.executable || len(def.handlers) != len(handlers) || len(rules)+len(handlers) > 256 {
			return errPackCardUnsupported
		}
		if s.bindingID == "" {
			registry = storyCopy(original).(storyObject)
		} else {
			if len(def.issues) != 0 {
				return errPackCardUnsupported
			}
			// A standalone card has no pack-specific per-chat grants.
			// Flattening these actions would bypass the grant on reimport.
			for _, h := range def.handlers {
				for _, a := range h.actions {
					switch a.(storyObject)["type"] {
					case "prompt", "state":
						return errPackCardUnsupported
					}
				}
			}
			owners[s.bindingID] = true
		}
		for i, item := range handlers {
			row := storyCopy(item).(storyObject)
			if s.bindingID != "" {
				p.renameRule(row, active[s.bindingID], fmt.Sprintf("/director/eventRules/rules/%d", i), true)
			}
			expected = append(expected, row["id"].(string))
			rules = append(rules, row)
		}
	}
	registry["rules"] = rules
	// A merged list can violate registry byte/slot limits or turn a
	// previously disabled handler into an executable one after a rename.
	checked := parseEventDefinition(registry, storyDefault(p.own, "v", 1))
	var actual []string
	for _, h := range checked.handlers {
		actual = append(actual, h.id)
	}
	if !checked.executable || !slices.Equal(actual, expected) {
		return errPackCardUnsupported
	}
	director["eventRules"] = registry
	return nil
}

func (p *cardExportPlan) renameRule(row storyObject, source composedPack, path string, handler bool) {
	eventName := func(pointer, original string) string {
		for _, ref := range source.references {
			if ref.pointer == pointer {
				return p.localName("event", ref.targetBindingID, "", ref.localID)
			}
		}
		return p.localName("event", source.bindingID, "", original)
	}
	kind := "rule"
	if handler {
		kind = "handler"
		row["name"] = eventName(path+"/name", row["name"].(string))
	}
	row["id"] = p.localName(kind, source.bindingID, "", row["id"].(string))
	for i, item := range row["do"].([]any) {
		action := item.(storyObject)
		if action["type"] == "event" {
			action["name"] = eventName(fmt.Sprintf("%s/do/%d/name", path, i), action["name"].(string))
		}
	}
}
