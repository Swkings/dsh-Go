package tavern

import "encoding/json"

// Only the explicit script picker accepts Dart settings. Check identities
// within the source tree before the destination can remap colliding IDs.
func legacyScriptRows(document scriptRow) []any {
	version, _ := document["version"].(json.Number)
	if n, err := version.Float64(); err != nil || n != 1 ||
		!optionalScriptField[scriptRow](document, "scriptData") || !optionalScriptField[scriptRow](document, "scriptButtons") {
		return nil
	}
	rows, _ := document["scriptLibrary"].([]any)
	source := scriptLibrary{index: map[string]scriptNode{"": {}}}
	if rows == nil || source.adopt(nil, rows, false) != nil {
		return nil
	}
	data, _ := document["scriptData"].(scriptRow)
	buttons, _ := document["scriptButtons"].(scriptRow)
	for id, entry := range source.index {
		row := entry.raw
		if row["type"] != "script" {
			continue
		}
		// Data belongs exclusively to its live carrier. Button metadata
		// stays on the leaf, with only the rows replaced when present.
		delete(row, "data")
		if value, ok := data[id]; ok {
			row["data"] = value
		}
		if value, ok := buttons[id]; ok {
			button, _ := row["button"].(scriptRow)
			if button == nil {
				button = scriptRow{}
				row["button"] = button
			}
			button["buttons"] = value
		}
	}
	return rows
}
