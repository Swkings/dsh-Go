package tavern

import (
	"fmt"
	"math"
	"reflect"
	"slices"
)

func (d *storyDefinition) initial() storyObject {
	var id any
	if len(d.acts) > 0 {
		id = d.acts[0].id
	}
	return storyObject{
		"version": 1, "definitionFingerprint": d.fingerprint,
		"actId": id, "actTurns": int64(0), "completed": len(d.acts) == 0,
		"unlockedEndings": []any{}, "lastInvocationId": nil,
	}
}

func (d *storyDefinition) actIndex(id any) int {
	return slices.IndexFunc(d.acts, func(a storyAct) bool { return a.id == id })
}

func (d *storyDefinition) validEndings(raw any) bool {
	ids, ok := raw.([]any)
	if !ok {
		return false
	}
	seen := map[string]bool{}
	for _, item := range ids {
		id, ok := item.(string)
		if !ok || seen[id] || !slices.ContainsFunc(d.endings, func(e storyEnding) bool { return e.id == id }) {
			return false
		}
		seen[id] = true
	}
	return true
}

func (d *storyDefinition) checkRuntime(runtime any, issues []any) []any {
	saved, ok := runtime.(storyObject)
	if !ok || !storyFinite(saved) {
		return append(issues, storyIssue("story_runtime_shape", "", "Saved story runtime must be a finite JSON object."))
	}
	if !storyVersionOne(saved["version"]) {
		issues = append(issues, storyIssue("story_runtime_version", "/version", "Saved story runtime version is not supported."))
	}
	if saved["definitionFingerprint"] != d.fingerprint {
		issues = append(issues, storyIssue("story_runtime_definition", "/definitionFingerprint", "Saved progress belongs to a different story definition and remains read-only."))
	}
	turns, turnsOK := storyInt(saved["actTurns"])
	if !turnsOK {
		issues = append(issues, storyIssue("story_runtime_turns", "/actTurns", "Saved act turns must be a nonnegative integer."))
	}
	completed, ok := saved["completed"].(bool)
	if !ok {
		issues = append(issues, storyIssue("story_runtime_completed", "/completed", "Saved completed flag must be a boolean."))
	}
	id, hasID := saved["actId"]
	if !hasID || len(d.acts) == 0 && (id != nil || !turnsOK || turns != 0 || !completed) ||
		len(d.acts) > 0 && (d.actIndex(id) < 0 || completed && d.acts[len(d.acts)-1].id != id) {
		issues = append(issues, storyIssue("story_runtime_act", "/actId", "Saved current act is inconsistent with this definition."))
	}
	if !d.validEndings(saved["unlockedEndings"]) {
		issues = append(issues, storyIssue("story_runtime_endings", "/unlockedEndings", "Saved ending ids must be unique declared ids."))
	}
	invocation, exists := saved["lastInvocationId"]
	text, _ := invocation.(string)
	if !exists || invocation != nil && storyBlank(text) {
		issues = append(issues, storyIssue("story_runtime_invocation", "/lastInvocationId", "Saved invocation must be null or a nonempty string."))
	}
	return issues
}

func (a storyAct) view() storyObject {
	obj := storyObject{"id": a.id, "title": a.title, "goal": a.goal, "minTurns": a.min, "maxTurns": nil}
	if a.max != nil {
		obj["maxTurns"] = *a.max
	}
	if a.tension != nil {
		obj["tension"] = a.tension
	}
	return obj
}

func (d *storyDefinition) inspect(runtime any, exists bool) storyObject {
	return d.snapshot(runtime, exists, nil)
}

func (d *storyDefinition) snapshot(runtime any, exists bool, extra []any) storyObject {
	issues := storyCopy(d.issues).([]any)
	executable := !storyInvalid(issues)
	if exists {
		issues = d.checkRuntime(runtime, issues)
	}
	issues = append(issues, extra...)
	valid := !storyInvalid(issues)
	view := storyObject{
		"defined": true, "executable": executable, "initialized": exists, "valid": valid, "fingerprint": d.fingerprint,
		"currentActId": nil, "currentActIndex": nil, "actTurns": nil, "completed": nil,
		"currentAct": nil, "unlockedEndings": []any{}, "issues": issues,
	}
	if !valid {
		return view
	}
	saved := d.initial()
	if exists {
		saved = runtime.(storyObject)
	}
	view["actTurns"], view["completed"] = saved["actTurns"], saved["completed"]
	view["unlockedEndings"] = storyCopy(saved["unlockedEndings"])
	if i := d.actIndex(saved["actId"]); i >= 0 {
		view["currentActId"], view["currentActIndex"], view["currentAct"] = saved["actId"], i, d.acts[i].view()
	}
	return view
}

func (d *storyDefinition) unchanged(runtime any, exists bool, extra ...any) storyObject {
	view := d.snapshot(runtime, exists, extra)
	return storyObject{
		"version": 1, "valid": view["valid"], "runtimeExists": exists, "initialized": false, "changed": false,
		"runtime": storyCopy(runtime), "snapshot": view, "changes": []any{}, "effects": []any{}, "issues": storyCopy(view["issues"]),
	}
}

// A settlement only touches these runtime fields. Preserve the native order
// and unknown annotations, including across a JSON round trip.
func storyChanges(before, after storyObject) []any {
	changes := []any{}
	for _, key := range []string{"version", "definitionFingerprint", "actId", "actTurns", "completed", "unlockedEndings", "lastInvocationId"} {
		old, exists := before[key]
		next := after[key]
		if exists && key == "actTurns" {
			old, _ = storyInt(old)
			next, _ = storyInt(next)
		}
		if exists && reflect.DeepEqual(old, next) {
			continue
		}
		change := storyObject{"path": "/" + key, "oldExists": exists, "newExists": true, "new": storyCopy(next)}
		if exists {
			change["old"] = storyCopy(old)
		}
		changes = append(changes, change)
	}
	return changes
}

// The caller admits only committed main invocations. Every mutation is
// speculative until all eligible act and ending conditions succeed.
func (d *storyDefinition) settle(runtime any, exists bool, state any, invocation string) storyObject {
	before := d.inspect(runtime, exists)
	if before["valid"] != true || before["executable"] != true {
		return d.unchanged(runtime, exists)
	}
	if storyBlank(invocation) {
		return d.unchanged(runtime, exists, storyIssue("story_invocation", "", "A settling invocation must have a nonempty id."))
	}
	var old storyObject
	candidate := d.initial()
	if exists {
		old = runtime.(storyObject)
		if old["lastInvocationId"] == invocation {
			return d.unchanged(runtime, exists)
		}
		candidate = storyCopy(old).(storyObject)
	}
	if !storyFinite(state) {
		return d.unchanged(runtime, exists, storyIssue("story_state", "", "Final state supplied to story conditions must be finite JSON."))
	}
	var issues []any
	matches := func(expr any, path string) bool {
		value, causes := evaluateStoryExpression(expr, state)
		issues = storyConditions(issues, causes, path)
		return len(causes) == 0 && storyTruthy(value)
	}
	effects := []any{}
	if candidate["completed"] != true {
		i := d.actIndex(candidate["actId"])
		act := d.acts[i]
		turns, _ := storyInt(candidate["actTurns"])
		if turns == math.MaxInt64 {
			return d.unchanged(runtime, exists, storyIssue("story_turn_overflow", "/actTurns", "Act turn counter cannot be incremented exactly."))
		}
		turns++
		candidate["actTurns"] = turns
		forced := act.max != nil && turns >= *act.max
		if turns >= act.min && (forced || matches(act.when, fmt.Sprintf("/acts/%d/when", act.index))) {
			last := i+1 == len(d.acts)
			candidate["completed"] = last
			var to any
			if !last {
				to = d.acts[i+1].id
				candidate["actId"], candidate["actTurns"] = to, int64(0)
			}
			reason := "condition"
			if forced {
				reason = "maximum"
			}
			effects = append(effects, storyObject{"type": "advance", "source": "story", "fromActId": act.id, "toActId": to, "completed": last, "reason": reason})
		}
	}
	unlocked := candidate["unlockedEndings"].([]any)
	for _, ending := range d.endings {
		if !slices.Contains(unlocked, any(ending.id)) && matches(ending.when, fmt.Sprintf("/endings/%d/when", ending.index)) {
			unlocked = append(unlocked, ending.id)
			effects = append(effects, storyObject{"type": "unlock", "kind": "ending", "source": "story", "id": ending.id, "title": ending.title})
		}
	}
	if len(issues) > 0 {
		return d.unchanged(runtime, exists, issues...)
	}
	candidate["unlockedEndings"], candidate["lastInvocationId"] = unlocked, invocation
	for i, effect := range effects {
		effect.(storyObject)["effectId"] = fmt.Sprintf("%s:story:%d", invocation, i)
	}
	view := d.inspect(candidate, true)
	return storyObject{
		"version": 1, "valid": true, "runtimeExists": true, "initialized": !exists, "changed": true,
		"runtime": candidate, "snapshot": view, "changes": storyChanges(old, candidate), "effects": effects, "issues": storyCopy(view["issues"]),
	}
}
