package tavern

import (
	"context"
	"encoding/json"
)

// Physical SQLite checkpoints, portable overrides and the group's initial
// state have already been resolved. Remap each branch, not just the leaf.
func (m *migration) remapPackRuntime(ctx context.Context, t tree, meta fields) error {
	for i, n := range t {
		if err := ctx.Err(); err != nil {
			return err
		}
		state := meta
		if i != 0 {
			state = n.macroState()
		}
		updated := m.remapPackCarrier(state[packRuntimeKey])
		if i != 0 && n.LegacyPackEventAudit {
			runtime := updated
			if runtime == nil {
				runtime = state[packRuntimeKey]
			}
			id, _ := storyJSON(state[packConfigKey]).(string)
			s := t[0].PackStates[id]
			if queue := m.remapLegacyQueue(n, s, runtime); queue != nil {
				updated = queue
				t[i].LegacyPromptCheck = queueCheck(s.LegacyCheck, queue)
			}
		}
		if updated == nil {
			continue
		}
		if i == 0 {
			meta[packRuntimeKey] = updated
			n.Row["chat_metadata"] = encoded(meta)
		} else if err := n.putMacroState(fields{packRuntimeKey: updated}); err != nil {
			return errDatabase
		}
	}
	return nil
}

// A skipped binding can have exactly the same IDs as an unrelated local
// installation. Keep its opaque history, but detach its runtime identity.
func (m *migration) remapPackCarrier(raw json.RawMessage) json.RawMessage {
	var root, bindings fields
	if raw == nil || json.Unmarshal(raw, &root) != nil || !storyVersionOne(storyJSON(root["v"])) ||
		json.Unmarshal(root["bindings"], &bindings) != nil {
		return nil
	}
	changed := false
	for binding, value := range bindings {
		var row fields
		var old string
		if json.Unmarshal(value, &row) != nil || json.Unmarshal(row["installedPackId"], &old) != nil || old == "" {
			continue
		}
		local := m.packIDs[old]
		if local == "" || m.migratedBindings[binding] != old {
			local = legacyID("detached-pack", old)
		}
		if local != old {
			row["installedPackId"] = encoded(local)
			bindings[binding] = encoded(row)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	root["bindings"] = encoded(bindings)
	return encoded(root)
}
