package tavern

import (
	"fmt"
	"slices"
	"strings"
)

type storyObject = map[string]any

type storyDefinition struct {
	fingerprint string
	acts        []storyAct
	endings     []storyEnding
	issues      []any
}

type storyAct struct {
	id, title, goal string
	when, tension   any
	min             int64
	max             *int64
	index           int
}

type storyEnding struct {
	id, title string
	when      any
	index     int
}

func storyIssue(code, path, message string) storyObject {
	return storyObject{"kind": "invalid", "code": code, "path": path, "message": message}
}

func (d *storyDefinition) invalid(code, path, message string) {
	d.issues = append(d.issues, storyIssue(code, path, message))
}

func storyInvalid(issues []any) bool {
	return slices.ContainsFunc(issues, func(item any) bool { return item.(storyObject)["kind"] == "invalid" })
}

func (d *storyDefinition) unknown(obj storyObject, path string, known ...string) {
	for _, key := range storyKeys(obj) {
		if slices.Contains(known, key) {
			continue
		}
		escaped := strings.NewReplacer("~", "~0", "/", "~1").Replace(key)
		d.issues = append(d.issues, storyObject{"kind": "unknown", "code": "story_annotation", "path": path + "/" + escaped, "message": "Unknown story annotation is preserved without execution."})
	}
}

func storyConditions(issues []any, causes []map[string]any, path string) []any {
	for _, cause := range causes {
		issue := storyIssue("story_condition", path, "Story condition is invalid.")
		issue["cause"] = cause
		issues = append(issues, issue)
	}
	return issues
}

// The expression compiler visits the unselected branch, but evaluating the
// definition never runs the author's condition against an invented state.
func (d *storyDefinition) compile(expr any, path string) {
	_, issues := evaluateStoryExpression(storyObject{"if": []any{false, expr, false}}, nil)
	d.issues = storyConditions(d.issues, issues, path+"/when")
}

func parseStory(raw, version any) *storyDefinition {
	if raw == nil {
		return nil
	}
	d := &storyDefinition{issues: []any{}}
	finite := storyFinite(version) && storyFinite(raw)
	d.fingerprint = storyFingerprint(raw, version, finite)
	obj, ok := raw.(storyObject)
	if !finite || !ok {
		d.invalid("story_shape", "", "Story definition must be a finite JSON object.")
		return d
	}
	if !storyVersionOne(version) {
		d.invalid("story_version", "", "This story version is preserved but not executable.")
		return d
	}
	if encoded, _ := directJSON(obj); len(encoded) > 1024*1024 {
		d.invalid("story_definition_limit", "", "Story definition exceeds one MiB of encoded UTF-8 JSON.")
		return d
	}
	for _, key := range []string{"acts", "endings"} {
		if entries, _ := obj[key].([]any); len(entries) > 256 {
			d.invalid("story_declaration_limit", "/"+key, "At most 256 declarations are supported in this array.")
		}
	}
	if len(d.issues) != 0 {
		return d
	}
	if value, present := obj["outline"]; present {
		if _, ok := value.(string); !ok {
			d.invalid("story_outline", "/outline", "Outline must be a string.")
		}
	}
	if value, present := obj["acts"]; present {
		d.parseActs(value)
	}
	if value, present := obj["endings"]; present {
		d.parseEndings(value)
	}
	if value, present := obj["tension"]; present {
		values, ok := value.([]any)
		if !ok || len(values) != len(d.acts) || slices.ContainsFunc(values, func(v any) bool { return !storyNumber(v) }) {
			d.invalid("story_tension", "/tension", "Tension must contain one finite number per act.")
		} else {
			for i, value := range values {
				d.acts[i].tension = value
			}
		}
	}
	d.unknown(obj, "", "outline", "acts", "tension", "endings")
	return d
}

func storyDefault(obj storyObject, key string, fallback any) any {
	if v, ok := obj[key]; ok {
		return v
	}
	return fallback
}

func storyBlank(s string) bool { return strings.TrimFunc(s, directorSpace) == "" }

func (d *storyDefinition) parseActs(value any) {
	acts, ok := value.([]any)
	if !ok {
		d.invalid("story_acts", "/acts", "Acts must be an array.")
		return
	}
	seen := map[string]bool{}
	for i, entry := range acts {
		path := fmt.Sprintf("/acts/%d", i)
		act, ok := entry.(storyObject)
		if !ok {
			d.invalid("story_act", path, "Each act must be an object.")
			continue
		}
		id, _ := act["id"].(string)
		title, titleOK := storyDefault(act, "title", "").(string)
		goal, goalOK := storyDefault(act, "goal", "").(string)
		low, minOK := storyInt(storyDefault(act, "minTurns", 0))
		high, maxOK := storyInt(act["maxTurns"])
		_, hasMax := act["maxTurns"]
		valid := true
		if storyBlank(id) || seen[id] {
			d.invalid("story_act_id", path+"/id", "Act id must be a unique nonempty string.")
			valid = false
		}
		seen[id] = true
		if !titleOK || !goalOK {
			d.invalid("story_act_text", path, "Act title and goal must be strings when present.")
			valid = false
		}
		if !minOK || hasMax && (!maxOK || high < low) {
			d.invalid("story_act_turns", path, "Turn bounds must be nonnegative integers with maxTurns >= minTurns.")
			valid = false
		}
		when := storyCopy(storyDefault(act, "when", false))
		d.compile(when, path)
		d.unknown(act, path, "id", "title", "goal", "when", "minTurns", "maxTurns")
		if valid {
			entry := storyAct{id: id, title: title, goal: goal, when: when, min: low, index: i}
			if hasMax {
				entry.max = &high
			}
			d.acts = append(d.acts, entry)
		}
	}
}

func (d *storyDefinition) parseEndings(value any) {
	endings, ok := value.([]any)
	if !ok {
		d.invalid("story_endings", "/endings", "Endings must be an array.")
		return
	}
	seen := map[string]bool{}
	for i, entry := range endings {
		path := fmt.Sprintf("/endings/%d", i)
		ending, ok := entry.(storyObject)
		if !ok {
			d.invalid("story_ending", path, "Each ending must be an object.")
			continue
		}
		id, _ := ending["id"].(string)
		title, _ := ending["title"].(string)
		valid := true
		if storyBlank(id) || seen[id] {
			d.invalid("story_ending_id", path+"/id", "Ending id must be a unique nonempty string.")
			valid = false
		}
		seen[id] = true
		if storyBlank(title) {
			d.invalid("story_ending_title", path+"/title", "Ending title must be a nonempty string.")
			valid = false
		}
		if _, ok := ending["when"]; !ok {
			d.invalid("story_ending_when", path+"/when", "Ending condition must be explicitly declared.")
			valid = false
		}
		when := storyCopy(ending["when"])
		d.compile(when, path)
		d.unknown(ending, path, "id", "title", "when")
		if valid {
			d.endings = append(d.endings, storyEnding{id: id, title: title, when: when, index: i})
		}
	}
}
