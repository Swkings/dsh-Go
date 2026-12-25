package tavern

import (
	"bytes"
	"encoding/json"
)

// In DSH v1 only an explicitly absent slot turns a JSON null into padding.
// An actual null overrides the portable snapshot just like any other value.
func (n node) paddedSlot() bool {
	var extra struct {
		DSHGo struct {
			ChatJSONL struct {
				Version             int
				HasMessageVariables *bool
			}
		}
	}
	if json.Unmarshal(n.Row["extra"], &extra) != nil {
		return false
	}
	p := extra.DSHGo.ChatJSONL
	return p.Version == 1 && p.HasMessageVariables != nil && !*p.HasMessageVariables
}

func (n *node) bindJSONLState(values []json.RawMessage, index, count int) error {
	// A local ST slot alone does not make a complete historical DSH snapshot.
	n.FullState = n.macroState() != nil
	if values == nil {
		return nil
	}
	n.SwipeVars = []json.RawMessage{nil}
	if len(values) > count {
		n.SwipeVars = append(n.SwipeVars, values[count:]...)
	}
	if index >= len(values) || string(values[index]) == "null" && n.paddedSlot() {
		return nil
	}
	n.SwipeVars[0] = values[index]
	return n.putMacroState(fields{"messageVariables": values[index]})
}

func (t tree) jsonlVariables(ways []int) []json.RawMessage {
	var variables []json.RawMessage
	for index, i := range ways {
		n := t[i]
		value := n.macroState()["messageVariables"]
		if value == nil && len(n.SwipeVars) == 0 {
			continue
		}
		if variables == nil {
			variables = make([]json.RawMessage, len(ways))
		}
		// Older Go trees may have a detached ST value but no corresponding snapshot.
		if value == nil && len(n.SwipeVars) > 0 && string(n.SwipeVars[0]) != "null" {
			value = n.SwipeVars[0]
		}
		variables[index] = value
	}
	return variables
}

func (n node) variableExtra(selected node, variables []json.RawMessage, index int) json.RawMessage {
	raw := n.jsonlExtra(selected)
	if variables == nil || variables[index] != nil && !bytes.Contains(raw, []byte("chatJsonl")) {
		return raw
	}
	// Deletion, promotion and new siblings can all leave holes in the ST array.
	// Preserve their absence across export/reimport instead of inventing nulls.
	extra, own, portable := fields{}, fields{}, fields{}
	if !readObject(raw, &extra) || !readObject(extra["dshgo"], &own) || !readObject(own["chatJsonl"], &portable) ||
		len(portable) > 0 && string(portable["version"]) != "1" {
		return raw
	}
	portable["version"] = encoded(1)
	portable["hasMessageVariables"] = encoded(variables[index] != nil)
	own["chatJsonl"] = encoded(portable)
	extra["dshgo"] = encoded(own)
	return encoded(extra)
}
