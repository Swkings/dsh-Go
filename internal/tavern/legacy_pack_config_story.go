package tavern

import (
	"encoding/json"
	"maps"
)

// Unlike a display projection, a malformed element cannot be skipped when
// checking ordered sources or the flattened resource ledger.
func legacyConfigRows(raw any) []storyObject {
	items, ok := raw.([]any)
	rows := stateRows(items)
	if !ok || len(rows) != len(items) {
		return nil
	}
	return rows
}

func legacyConfigFacts(identity storyObject) map[string]storyObject {
	facts := map[string]storyObject{}
	for _, row := range legacyConfigRows(identity["definitions"]) {
		path, _ := row["path"].(string)
		if path == "" || facts[path] != nil || !stateEqual(row["issues"], []any{}) {
			return nil
		}
		facts[path] = row
	}
	return facts
}

func legacyConfigStory(identity storyObject, mapping any) json.RawMessage {
	effective, _ := identity["effective"].(storyObject)
	if !stateEqual(identity["conflicts"], []any{}) || !legacyStateless(effective) {
		return nil
	}
	owner := legacyStoryOwner(identity, legacyConfigRows(mapping), effective["story"])
	if owner == nil {
		return nil
	}
	facts := legacyConfigFacts(identity)
	story, state, events := facts["/story"], facts["/state"], facts["/director/eventRules"]
	refs := legacyConfigRows(facts["/references"]["items"])
	if story["present"] != true || story["executable"] != true || !stateEqual(story["source"], owner) ||
		state["present"] != false || state["compositionEligible"] != true || !stateEqual(state["rules"], []any{}) ||
		events["present"] != false || events["compositionEligible"] != true || !stateEqual(events["registries"], []any{}) ||
		facts["/director/secretSlots"]["present"] != false || refs == nil {
		return nil
	}
	for _, ref := range refs {
		if ref["kind"] == "event" {
			return nil
		}
	}
	found := false
	for _, field := range legacyConfigRows(identity["fieldSources"]) {
		if field["path"] == "/story" {
			if found || field["sourcePath"] != "/story" || !stateEqual(field["winner"], owner) {
				return nil
			}
			found = true
		}
	}
	if !found {
		return nil
	}
	d := parseStory(effective["story"], 1)
	if d == nil || len(d.issues) != 0 {
		return nil
	}
	return encoded(effective["story"])
}

func legacyStateless(raw storyObject) bool {
	_, state := raw["state"]
	director, ok := raw["director"].(storyObject)
	_, protected := director["secretSlots"]
	_, events := director["eventRules"]
	_, declared := raw["director"]
	return storyVersionOne(storyDefault(raw, "v", 1)) && !state && (!declared || ok && !protected && !events)
}

// Dart sorts card sources by id. Only the host contributes definitions,
// even when another member was the speaker of the archived turn.
func legacyHostStory(cards storyObject, sources []storyObject, host string) (storyObject, any) {
	var owner storyObject
	var selected any
	for i, id := range storyKeys(cards) {
		card, _ := cards[id].(storyObject)
		extensions, _ := card["extensions"].(storyObject)
		raw, present := extensions["dshgo"]
		source := sources[i]
		if source["kind"] != "card" || source["characterId"] != id || source["rawPresent"] != present || !stateEqual(source["raw"], raw) {
			return nil, nil
		}
		if id != host {
			if !stateEqual(source["roles"], []any{}) {
				return nil, nil
			}
			continue
		}
		ext, _ := raw.(storyObject)
		if card["present"] != true || !stateEqual(source["roles"], []any{"host"}) || present && ext == nil || !legacyStateless(ext) {
			return nil, nil
		}
		owner = storyObject{"kind": "card", "characterId": id}
		selected = ext["story"]
	}
	return owner, selected
}

// Recheck the winner against the saved declarations. Later sources replace
// the entire story but cannot undo a lower source's protected declaration.
func legacyStoryOwner(identity storyObject, mapping []storyObject, story any) storyObject {
	cards, _ := identity["cards"].(storyObject)
	host, _ := identity["hostCharacterId"].(string)
	bindings, _ := identity["bindings"].(storyObject)
	scopes := legacyConfigRows(bindings["scopes"])
	sources := legacyConfigRows(identity["sources"])
	if mapping == nil || len(sources) < len(cards) || len(scopes) != len(cards)+2 {
		return nil
	}
	owner, selected := legacyHostStory(cards, sources, host)
	if owner == nil {
		return nil
	}
	sources = sources[len(cards):]
	seen := map[string]bool{}
	targets := map[string]bool{}
	for i, scope := range scopes {
		kind := scope["scope"]
		target, _ := scope["targetId"].(string)
		switch i {
		case 0:
			if kind != "global" || scope["targetId"] != nil {
				return nil
			}
		case len(scopes) - 1:
			if kind != "chat" || target != identity["chatId"] {
				return nil
			}
		default:
			if kind != "character" || cards[target] == nil || targets[target] {
				return nil
			}
			targets[target] = true
		}
		rows := legacyConfigRows(scope["bindings"])
		if rows == nil || len(rows) > len(sources) {
			return nil
		}
		for _, binding := range rows {
			id, _ := binding["bindingId"].(string)
			entries := legacyConfigRows(binding["sourceMap"])
			if id == "" || seen[id] || entries == nil || len(entries) > len(mapping) {
				return nil
			}
			seen[id] = true
			for _, entry := range entries {
				want := maps.Clone(entry)
				want["bindingId"] = id
				if _, shadowed := entry["bindingId"]; shadowed || !stateEqual(mapping[0], want) {
					return nil
				}
				mapping = mapping[1:]
			}
			source := sources[0]
			sources = sources[1:]
			ref := storyObject{"kind": "pack", "scope": kind, "bindingId": id, "packRef": binding["packRef"]}
			if kind != "global" {
				ref["targetId"] = target
			}
			roles := []any{}
			if kind != "character" || target == host {
				roles = []any{"definition"}
			}
			if !legacyPackSource(source, ref, binding, roles) {
				return nil
			}
			if len(roles) == 0 || source["enabled"] == false {
				continue
			}
			ext, _ := source["raw"].(storyObject)
			inspection, _ := source["inspection"].(storyObject)
			checked, _ := inspection["dshgo"].(storyObject)
			if source["rawPresent"] != (source["raw"] != nil) || source["raw"] != nil && ext == nil || !legacyStateless(ext) ||
				!stateEqual(storyDefault(source, "schemaPatches", []any{}), []any{}) || !stateEqual(storyDefault(checked, "issues", []any{}), []any{}) {
				return nil
			}
			if value, present := ext["story"]; present {
				owner, selected = ref, value
			}
		}
	}
	if len(sources) != 0 || len(mapping) != 0 || !stateEqual(selected, story) {
		return nil
	}
	return owner
}

func legacyPackSource(source, ref, binding storyObject, roles []any) bool {
	pack, _ := binding["packRef"].(storyObject)
	installed, _ := pack["installedPackId"].(string)
	version, _ := pack["packVersion"].(string)
	if installed == "" || version == "" {
		return false
	}
	for key, value := range ref {
		if !stateEqual(source[key], value) {
			return false
		}
	}
	for _, key := range []string{"enabled", "available", "digest", "aliases"} {
		if !stateEqual(source[key], binding[key]) {
			return false
		}
	}
	enabled, ok := binding["enabled"].(bool)
	return ok && stateEqual(source["roles"], roles) && stateEqual(source["removed"], binding["versionRemoved"]) &&
		(!enabled || binding["removed"] == false && source["available"] == true && source["removed"] == false)
}
