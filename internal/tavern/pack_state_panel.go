package tavern

// Display hints never need rules, default expressions or arbitrary schema
// annotations. Keep only properties used by the state editor.
func packSchemaHints(value any) storyObject {
	root, _ := value.(storyObject)
	out := storyObject{}
	if show := root["x-dsh-show"]; stateDisplayHint(show) {
		out["x-dsh-show"] = show
	}
	for _, key := range []string{"minimum", "maximum"} {
		if v := root[key]; storyNumber(v) {
			out[key] = v
		}
	}
	if props, ok := root["properties"].(storyObject); ok {
		children := storyObject{}
		for key, child := range props {
			children[key] = packSchemaHints(child)
		}
		out["properties"] = children
	}
	if items, ok := root["items"].(storyObject); ok {
		out["items"] = packSchemaHints(items)
	}
	return out
}

func (v *stateView) projectPackState() {
	v.Schema = packSchemaHints(v.Schema)
	for i, issue := range v.Issues {
		v.Issues[i] = storyObject{"code": issue["code"]}
	}
	for i, effect := range v.Effects {
		row := storyObject{"type": effect["type"]}
		if effect["type"] == "notice" && len(v.HiddenPaths) == 0 {
			row["text"] = effect["text"]
		}
		v.Effects[i] = row
	}
	for i, change := range v.Changes {
		v.Changes[i] = storyObject{"path": change["path"], "actor": change["actor"]}
	}
}

func (edit *StateEdit) projectPackEdit() {
	for i, issue := range edit.Issues {
		edit.Issues[i] = storyObject{"code": issue["code"]}
	}
	for i, receipt := range edit.Receipts {
		clamps, _ := receipt["clamps"].([]any)
		adjustments := make([]storyObject, 0, len(clamps))
		for _, clamp := range stateRows(clamps) {
			adjustments = append(adjustments, storyObject{"path": clamp["path"]})
		}
		edit.Receipts[i] = storyObject{"accepted": receipt["accepted"], "changed": receipt["changed"], "clamps": adjustments}
	}
}
