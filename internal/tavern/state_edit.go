package tavern

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

type StateEdit struct {
	Applied  bool          `json:"applied"`
	Changed  bool          `json:"changed"`
	Snapshot StateSnapshot `json:"snapshot"`
	Issues   []storyObject `json:"issues"`
	Receipts []storyObject `json:"receipts"`
}

// A JSON string keeps the entered integer or explicit null intact across
// WebView bindings. The revision covers both the schema and selected leaf.
func (l *Library) SetStateValue(cardID, id, revision, path, valueJSON string) (StateEdit, error) {
	if !utf8.ValidString(valueJSON) || !json.Valid([]byte(valueJSON)) {
		return StateEdit{}, errStateInvalid
	}
	value := storyJSON(json.RawMessage(valueJSON))
	if !storyFinite(value) {
		return StateEdit{}, errStateInvalid
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy[id] {
		return StateEdit{}, errShelfBusy
	}
	v, err := l.readState(cardID, id)
	if err != nil {
		return StateEdit{}, err
	}
	if !v.Writable {
		return StateEdit{}, errStateProtected
	}
	if v.Revision != revision {
		return StateEdit{}, errStateStale
	}
	op := storyObject{"op": "set", "path": path, "value": value, "why": "你改的"}
	var result stateResult
	if v.Legacy {
		result = v.setLocal(path, value, op)
	} else if v.config != nil {
		session := startPackStateSession(v.config.composition, v.config.active, v.saved)
		accepted := session.apply([]any{op}, "user", "user")
		result = session.finish(accepted)
	} else {
		raw, exists := v.saved["dshgoStateRuntime"]
		result = applyState(v.definition, v.Values, v.ValueExists, storyJSON(raw), exists, []any{op}, "user")
	}
	edit := StateEdit{Applied: result.Applied, Changed: result.Applied && result.Changed, Snapshot: v.StateSnapshot, Issues: stateRows(result.Issues), Receipts: stateRows(result.Receipts)}
	if v.config != nil {
		edit.projectPackEdit()
	}
	if !edit.Applied {
		return edit, nil
	}
	if err = v.commitEdit(result); err != nil {
		return StateEdit{}, err
	}
	readback, err := l.readState(cardID, id)
	if err != nil {
		return StateEdit{}, err
	}
	edit.Snapshot = readback.StateSnapshot
	return edit, nil
}

func (v *stateView) setLocal(path string, value any, op storyObject) stateResult {
	reject := func() stateResult {
		return stateResult{Issues: []any{storyObject{"kind": "state", "code": "legacy-pointer", "path": path}}}
	}
	tokens, issue := stateTokens(path)
	if issue != nil {
		return reject()
	}
	old, exists := stateLookup(v.Values, tokens)
	if path == "" {
		if _, ok := value.(storyObject); !ok {
			return reject()
		}
		exists = v.ValueExists
	}
	next, issue := statePut(storyCopy(v.Values), tokens, value, false)
	if issue != nil {
		return reject()
	}
	changed := !exists || !stateEqual(old, value)
	r := stateResult{Value: next, ValueExists: true, Valid: true, Applied: true, Changed: changed,
		Receipts: []any{storyObject{"index": 0, "source": "user", "actor": "user", "operation": op, "accepted": true, "changed": changed, "clamps": []any{}, "issues": []any{}}}}
	if changed {
		r.Changes = []any{storyObject{"path": path, "oldExists": exists, "old": old, "newExists": true, "new": value, "actor": "user", "why": op["why"]}}
	}
	return r
}

func (v *stateView) commitEdit(result stateResult) error {
	invocation := rand.Text()
	saved := fields{}
	if v.Legacy {
		saved["variables"] = encoded(result.Value)
	} else {
		saved = v.saved
		v.config.adopt(v.t, saved)
		saveStateResult(saved, result, invocation)
	}
	if err := v.t[v.NodeID].writeState(saved, result, invocation); err != nil {
		return err
	}
	v.t.recordRun("state.user", v.NodeID, result.runResult(result.Receipts))
	v.t[0].Revision++
	return v.store()
}

func (v *stateView) store() error {
	data, err := json.Marshal(v.t)
	if err != nil || save(v.path+".tree", data) != nil {
		return errShelfStorage
	}
	return nil
}

func (leaf node) writeState(saved fields, result stateResult, invocation string) error {
	if err := leaf.putMacroState(saved); err != nil {
		return err
	}
	var extra, own fields
	if !readObject(leaf.Row["extra"], &extra) || !readObject(extra["dshgo"], &own) {
		return errShelfStorage
	}
	own["stateInvocation"] = encoded(storyObject{"version": 1, "id": invocation})
	own["stateEffects"] = encoded(stateRows(result.Effects))
	own["stateChanges"] = encoded(stateRows(result.Changes))
	own["stateIssues"] = encoded(stateRows(result.Issues))
	extra["dshgo"] = encoded(own)
	leaf.Row["extra"] = encoded(extra)
	return nil
}

func saveStateResult(saved fields, r stateResult, invocation string) {
	if r.PackRuntime != nil {
		saved[packRuntimeKey] = r.PackRuntime
	}
	if r.ValueExists {
		vars, _ := storyJSON(saved["messageVariables"]).(storyObject)
		if vars == nil {
			vars = storyObject{}
		}
		vars["dshgo"] = r.Value
		saved["messageVariables"] = encoded(vars)
	}
	runtime, _ := r.Runtime.(storyObject)
	for i, item := range r.Effects {
		effect := item.(storyObject)
		effect["invocationId"] = invocation
		effect["effectId"] = fmt.Sprintf("%s:effect:%d", invocation, i)
		if effect["type"] != "prompt" || effect["source"] == "directorEvent" {
			continue
		}
		if runtime == nil {
			runtime = storyObject{"version": 1}
		}
		pending, _ := runtime["pendingPrompts"].([]any)
		p := storyObject{"id": effect["effectId"], "text": effect["text"], "invocationId": invocation}
		for _, key := range []string{"ruleId", "executionSource", "localId"} {
			if value, ok := effect[key]; ok {
				p[key] = value
			}
		}
		runtime["pendingPrompts"] = append(pending, p)
	}
	if runtime != nil {
		saved["dshgoStateRuntime"] = encoded(runtime)
	}
}
