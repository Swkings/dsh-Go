package tavern

type packReference struct {
	pointer, kind, localID, targetBindingID string
	card, resolved                          bool
}

type packDeclaration struct {
	raw            storyObject
	problem        string
	aliases        map[string]string
	references     []any
	events, assets map[string]bool
	components     map[string]int
}

func newPackDeclaration(manifest storyObject, definition bool) packDeclaration {
	value, present := manifest["dshgo"]
	raw, ok := value.(storyObject)
	d := packDeclaration{raw: raw}
	version, specified := raw["v"]
	if !specified {
		version = 1
	}
	if present && !ok {
		d.problem = "dshgo_source_shape"
		return d
	}
	if !storyVersionOne(version) {
		d.problem = "dshgo_source_version"
		return d
	}
	d.assets = map[string]bool{}
	for _, row := range packRows(manifest["resources"]) {
		if id, ok := row["localId"].(string); ok && row["kind"] == "asset" {
			d.assets[id] = true
		}
	}
	d.components = map[string]int{}
	components, _ := raw["components"].(storyObject)
	for _, row := range packRows(components["custom"]) {
		if id, ok := row["id"].(string); ok {
			d.components[id]++
		}
	}
	// A roster-only pack may provide an asset but cannot declare handlers.
	if definition {
		d.references, _ = manifest["references"].([]any)
		director, _ := raw["director"].(storyObject)
		if rules := director["eventRules"]; rules != nil {
			registry := parseEventDefinition(rules, version)
			if !registry.executable {
				return d
			}
			d.events = map[string]bool{}
			for _, h := range registry.handlers {
				d.events[h.name] = true
			}
		}
	}
	return d
}

func (c *packComposition) resolveReferences(r *composedPack, legacy packDeclaration, byID map[string]packDeclaration) {
	source := byID[r.bindingID]
	seen := map[string]bool{}
	for _, raw := range source.references {
		row, _ := raw.(storyObject)
		ptr, hasPointer := row["pointer"].(string)
		kind, hasKind := row["kind"].(string)
		name, hasSource := row["source"].(string)
		id, hasID := row["localId"].(string)
		path, _ := stateTokens(ptr)
		position := packReferencePosition(source.raw, path)
		valid := hasPointer && hasKind && hasSource && hasID
		duplicate := seen[ptr]
		if valid {
			seen[ptr] = true
		}
		ref := packReference{pointer: ptr, kind: kind, localID: id}
		if !valid || duplicate || position == "" || kind != position {
			r.issue("unsupported_reference")
			if position != "event" {
				continue
			}
			// A malformed explicit event target cannot fall back to the raw
			// action name, even if that name happens to exist on this source.
			ref = packReference{pointer: ptr, kind: "event"}
		} else {
			switch name {
			case "self":
				ref.targetBindingID = r.bindingID
			case "card":
				ref.card = true
			default:
				ref.targetBindingID = source.aliases[name]
			}
			target, found := byID[ref.targetBindingID]
			if ref.card {
				target, found = legacy, true
			} else if !found {
				ref.targetBindingID = ""
			}
			if found && target.problem == "" {
				switch kind {
				case "event":
					ref.resolved = target.events[id]
				case "component":
					ref.resolved = target.components[id] == 1
				case "asset":
					ref.resolved = target.assets[id]
				}
			}
			if !ref.resolved {
				r.issue("unresolved_reference")
			}
		}
		if ref.kind == "event" && !ref.resolved {
			if path[0] == "state" {
				c.stateReferencesEligible = false
			} else {
				c.eventReferencesEligible = false
			}
		}
		r.references = append(r.references, ref)
	}
}

// Only original declaration positions are reference-bearing. A numeric key in
// an object is not an array index; stateLookup checks canonical index spelling.
func packReferencePosition(raw storyObject, path []string) string {
	if _, ok := stateLookup(raw, path); !ok || len(path) < 2 {
		return ""
	}
	array := func(i int) bool {
		value, _ := stateLookup(raw, path[:i])
		_, ok := value.([]any)
		return ok
	}
	switch path[0] {
	case "components":
		if len(path) == 3 && path[1] == "enabled" && array(2) {
			return "component"
		}
	case "theme":
		theme, _ := raw["theme"].(storyObject)
		_, fonts := theme["fonts"].(storyObject)
		if len(path) == 2 && path[1] == "background" || len(path) == 3 && path[1] == "fonts" && fonts {
			return "asset"
		}
	case "cast":
		if array(1) && (len(path) == 3 && path[2] == "sprites" ||
			len(path) == 6 && path[2] == "card" && path[3] == "assets" && array(4) && path[5] == "uri") {
			return "asset"
		}
	case "state", "director":
		start := 2
		if path[0] == "director" {
			if path[1] != "eventRules" {
				return ""
			}
			start = 3
			if len(path) == 5 && path[2] == "rules" && array(3) && path[4] == "name" {
				return "event"
			}
		}
		if len(path) == start+4 && path[start-1] == "rules" && array(start) &&
			path[start+1] == "do" && array(start+2) && path[start+3] == "name" {
			value, _ := stateLookup(raw, path[:start+3])
			if action, ok := value.(storyObject); ok && action["type"] == "event" {
				return "event"
			}
		}
	}
	return ""
}
