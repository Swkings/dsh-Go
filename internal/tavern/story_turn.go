package tavern

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

const storyKey = "dshgoStoryRuntime"

var storySlots = []string{storyKey, "messageVariables", "dshgoStateRuntime", "dshgoPackDefinitionConfigId"}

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

func (t tree) storyView(card fields, leaf int) storyObject {
	d := storyFor(card)
	if d == nil {
		return nil
	}
	saved := t.storyState(leaf)
	raw, exists := saved[storyKey]
	view := d.inspect(storyJSON(raw), exists)
	if saved["dshgoPackDefinitionConfigId"] != nil || t.protectedBranch(leaf) {
		return storyObject{"valid": false, "unresolved": true, "issues": []any{storyIssue("story_gameplay_state_unavailable", "", "Missing historical configuration.")}}
	}
	return view
}

func (t tree) storyPanel(card fields, enabled bool) storyObject {
	leaf := t.leaf()
	view := t.storyView(card, leaf)
	if view == nil || view["unresolved"] == true {
		return view
	}
	view["automaticEnabled"] = enabled
	view["nodeId"] = leaf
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
	if raw == nil {
		return true
	}
	ledger, _ := storyJSON(raw).(storyObject)
	if !storyVersionOne(ledger["version"]) {
		return false
	}
	if value, ok := ledger["firedRules"]; ok {
		fired, ok := value.([]any)
		if !ok {
			return false
		}
		for _, rule := range fired {
			if _, ok := rule.(string); !ok {
				return false
			}
		}
	}
	if value, ok := ledger["pendingPrompts"]; ok {
		prompts, ok := value.([]any)
		if !ok {
			return false
		}
		ids := map[string]bool{}
		for _, item := range prompts {
			p, _ := item.(storyObject)
			id, hasID := p["id"].(string)
			_, hasText := p["text"].(string)
			if !hasID || !hasText || ids[id] {
				return false
			}
			ids[id] = true
		}
	}
	return true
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

// Only the last completed speaker settles a group round. The private tree
// and the response are published together by saveTurn.
func (run *modelTurn) settleStory(child int) error {
	card, _, err := run.lib.directorCard(strings.TrimSuffix(run.path, ".tree"))
	if err == errDirectorProtected {
		return nil
	}
	if err != nil {
		return err
	}
	d := storyFor(card)
	if d == nil {
		return nil
	}
	t := run.t
	saved := t.storyState(child)
	if saved["dshgoPackDefinitionConfigId"] != nil || t.protectedBranch(child) {
		return nil
	}
	extra, own := fields{}, fields{}
	if !readObject(t[child].Row["extra"], &extra) || !readObject(extra["dshgo"], &own) {
		return errors.New("tavern/invalid-extra")
	}
	for _, key := range []string{"storyInvocation", "storyChanges", "storyEffects", "storyIssues"} {
		delete(own, key)
	}
	value, issues := conditionDocument(card, saved)
	if len(issues) == 0 {
		raw, exists := saved[storyKey]
		invocation := rand.Text()
		candidate := d.settle(storyJSON(raw), exists, value, invocation)
		if candidate["valid"] == true {
			saved[storyKey] = encoded(candidate["runtime"])
			own["storyInvocation"] = encoded(storyObject{"version": 1, "id": invocation})
			own["storyChanges"] = encoded(candidate["changes"])
			effects := candidate["effects"].([]any)
			for _, effect := range effects {
				effect.(storyObject)["invocationId"] = invocation
			}
			own["storyEffects"] = encoded(effects)
		} else if d.inspect(storyJSON(raw), exists)["valid"] == true {
			issues = candidate["issues"].([]any)
		}
	}
	if len(issues) > 0 {
		own["storyIssues"] = encoded(issues)
	}
	extra["dshgo"] = encoded(own)
	t[child].Row["extra"] = encoded(extra)
	return t[child].putMacroState(saved)
}
