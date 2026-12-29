package tavern

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

const (
	storyKey = "dshgoStoryRuntime"
	eventKey = "dshgoDirectorEventRuntime"
)

var storySlots = []string{storyKey, eventKey, "messageVariables", "dshgoStateRuntime", packConfigKey, packRuntimeKey}

func (n node) protected(state fields) bool {
	return n.ProtectedState || state["dshgoSecretRuntime"] != nil || string(state["dshgoDirectorProtected"]) == "true"
}

func (t tree) protectedBranch(leaf int) bool {
	for i := leaf; i != 0; i = t[i].Parent {
		if t[i].protected(t[i].macroState()) {
			return true
		}
	}
	var meta fields
	json.Unmarshal(t[0].Row["chat_metadata"], &meta)
	return t[0].protected(meta)
}

// Message-only appends and older Go turns can lack a DSH snapshot. Follow
// parent links only. A saved null is evidence, not an invitation to reset.
func (t tree) storyState(leaf int) fields {
	out := fields{}
	for i := leaf; ; i = t[i].Parent {
		var state fields
		if i == 0 {
			json.Unmarshal(t[0].Row["chat_metadata"], &state)
		} else {
			state = t[i].macroState()
		}
		for _, key := range storySlots {
			if raw := state[key]; raw != nil && out[key] == nil {
				out[key] = raw
			}
		}
		if i == 0 || t[i].FullState {
			return out
		}
	}
}

func storyJSON(raw json.RawMessage) any {
	if raw == nil {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value any
	d.Decode(&value) // fields contains already parsed JSON tokens.
	return value
}

func storyFor(card fields) *storyDefinition {
	if card["story"] == nil {
		return nil
	}
	var version any = 1
	if raw := card["storyVersion"]; raw != nil {
		version = storyJSON(raw)
	}
	return parseStory(storyJSON(card["story"]), version)
}

// The branch can change after admission, notably when regenerating a reply.
// A snapshot on a sibling must not turn a plain card into a pack-bound one.
func (cfg *packStoryConfig) forBranch(t tree, leaf int) *packStoryConfig {
	if cfg != nil && cfg.fallback {
		saved := t.storyState(leaf)
		if saved[packConfigKey] == nil {
			return nil
		}
		if cfg.eventHost != nil && t.eventHostState(leaf, cfg.eventHost, saved) {
			history, _ := t.savedPackStory(leaf)
			return history
		}
	}
	return cfg
}

func unresolvedStory() storyObject {
	return storyObject{"valid": false, "unresolved": true, "issues": []any{storyIssue("story_gameplay_state_unavailable", "", "Missing historical configuration.")}}
}

func (t tree) storyView(card fields, leaf int, cfg *packStoryConfig) storyObject {
	var d *storyDefinition
	if cfg != nil {
		d = cfg.story
	} else {
		d = storyFor(card)
	}
	if d == nil {
		return nil
	}
	saved := t.storyState(leaf)
	if cfg != nil {
		if card == nil || cfg.protected || !cfg.accepts(t, leaf, saved) {
			return unresolvedStory()
		}
	} else if saved[packConfigKey] != nil || t.protectedBranch(leaf) {
		return unresolvedStory()
	}
	raw, exists := saved[storyKey]
	return d.inspect(storyJSON(raw), exists)
}

func (t tree) storyPanel(card fields, enabled bool) storyObject {
	leaf := t.leaf()
	cfg, ok := t.savedPackStory(leaf)
	if !ok {
		if state, verified := t.savedPackState(leaf); verified && state != nil || card != nil && (t.onlyPackEvents(leaf) || t.eventHostState(leaf, card, t.storyState(leaf))) {
			return nil
		}
		return unresolvedStory()
	}
	view := t.storyView(card, leaf, cfg)
	if view == nil || view["unresolved"] == true {
		return view
	}
	view["automaticEnabled"] = enabled
	view["nodeId"] = leaf
	if cfg != nil && cfg.historical || t[leaf].LegacyStoryAudit {
		// Dart extras can include arbitrary author annotations and event
		// payloads. Only the typed progress projection belongs in this view.
		view["historical"] = true
		return view
	}
	var extra struct {
		DSHGo struct{ StoryChanges, StoryEffects, StoryIssues []any }
	}
	json.Unmarshal(t[leaf].Row["extra"], &extra)
	view["changes"] = extra.DSHGo.StoryChanges
	view["effects"] = extra.DSHGo.StoryEffects
	view["issues"] = append(view["issues"].([]any), extra.DSHGo.StoryIssues...)
	return view
}

// A director may still advise on later turns within an act. A chapter or
// ending transition, even in a descendant, retires the previous context.
func sameStoryPhase(a, b storyObject) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a["valid"] == true && b["valid"] == true && a["fingerprint"] == b["fingerprint"] &&
		a["currentActId"] == b["currentActId"] && a["completed"] == b["completed"] &&
		slices.Equal(a["unlockedEndings"].([]any), b["unlockedEndings"].([]any))
}

func validStoryLedger(raw json.RawMessage) bool {
	return raw == nil || stateRuntimeIssue(storyJSON(raw)) == nil
}

func conditionDocument(card, state fields) (any, []any) {
	vars, _ := storyJSON(state["messageVariables"]).(storyObject)
	if state["messageVariables"] != nil && vars == nil || !validStoryLedger(state["dshgoStateRuntime"]) {
		return nil, []any{storyIssue("story_state", "", "Invalid saved state.")}
	}
	definition, _ := storyJSON(card["stateDefinition"]).(storyObject)
	if _, ok := definition["schema"]; !ok {
		return nil, nil
	}
	value, exists := vars["dshgo"]
	return value, validateStoryState(definition, value, exists)
}

// A continued message owns the last successful audit only when its
// invocation matches the saved progress. An inherited runtime is not enough.
func ownsStoryAudit(own fields, runtime any) bool {
	invocation, _ := storyJSON(own["storyInvocation"]).(storyObject)
	id, _ := invocation["id"].(string)
	progress, _ := runtime.(storyObject)
	return storyVersionOne(invocation["version"]) && !storyBlank(id) && progress["lastInvocationId"] == id
}

// Only the last completed speaker settles a group round. The private tree
// and the response are published together by saveTurn.
func (run *modelTurn) settleStory(child int) error {
	t := run.t
	saved := t.storyState(child)
	cfg := run.packs.story.forBranch(t, child)
	var card fields
	var d *storyDefinition
	if cfg != nil {
		if cfg.protected || !cfg.accepts(t, child, saved) {
			return nil
		}
		d = cfg.story
	} else {
		if saved[packConfigKey] != nil || t.protectedBranch(child) {
			return nil
		}
		var err error
		card, _, err = run.lib.directorCard(strings.TrimSuffix(run.path, ".tree"))
		if err == errDirectorProtected {
			return nil
		}
		if err != nil {
			return err
		}
		d = storyFor(card)
	}
	if d == nil {
		return nil
	}
	extra, own := fields{}, fields{}
	if !readObject(t[child].Row["extra"], &extra) || !readObject(extra["dshgo"], &own) {
		return errors.New("tavern/invalid-extra")
	}
	var value any
	var issues []any
	if cfg != nil && (cfg.state != nil || cfg.events != nil && cfg.events.composition.hostState != nil) {
		// accepts already validated the post-rule value against the
		// compiled schema shared by this turn's state and story.
		value = storyJSON(saved["messageVariables"]).(storyObject)["dshgo"]
	} else {
		value, issues = conditionDocument(card, saved)
	}
	result := storyObject{"committed": false, "issues": issues}
	raw, exists := saved[storyKey]
	runtime := storyJSON(raw)
	if len(issues) == 0 {
		invocation := rand.Text()
		candidate := d.settle(runtime, exists, value, invocation)
		result["issues"] = candidate["issues"]
		if candidate["valid"] == true {
			if cfg != nil {
				cfg.adopt(t, saved)
			}
			result["committed"], result["changes"], result["effects"] = true, candidate["changes"], candidate["effects"]
			saved[storyKey] = encoded(candidate["runtime"])
			own["storyInvocation"] = encoded(storyObject{"version": 1, "id": invocation})
			own["storyChanges"] = encoded(candidate["changes"])
			effects := candidate["effects"].([]any)
			for _, effect := range effects {
				effect.(storyObject)["invocationId"] = invocation
			}
			own["storyEffects"] = encoded(effects)
			delete(own, "storyIssues")
			t[child].LegacyStoryAudit = false
		} else if d.inspect(runtime, exists)["valid"] == true {
			issues = candidate["issues"].([]any)
		}
	}
	if result["committed"] == false && (child != run.parent || !ownsStoryAudit(own, runtime)) {
		for _, key := range []string{"storyInvocation", "storyChanges", "storyEffects", "storyIssues"} {
			delete(own, key)
		}
		if len(issues) > 0 {
			own["storyIssues"] = encoded(issues)
		}
	}
	extra["dshgo"] = encoded(own)
	t[child].Row["extra"] = encoded(extra)
	if err := t[child].putMacroState(saved); err != nil {
		return err
	}
	t.recordRun("story.rules", child, result)
	return nil
}
