package tavern

import (
	"encoding/json"
	"errors"
	"maps"
)

// JSONL carries full per-swipe state whereas local appends can be sparse.
// Only materialize the selected path and its exported alternatives. Preserve
// the director restriction without recreating a removed or private ledger.
func (t tree) prepareStoryExport() error {
	if t[0].StateDisabled {
		if raw := t[0].Row[stateDisabledHeader]; raw != nil && string(raw) != "false" && string(raw) != "true" {
			return errStateHeaderConflict
		}
		t[0].Row[stateDisabledHeader] = encoded(true)
	}
	var meta fields
	json.Unmarshal(t[0].Row["chat_metadata"], &meta)
	if t[0].ProtectedState {
		if meta == nil {
			meta = fields{}
		}
		meta["dshgoDirectorProtected"] = encoded(true)
		t[0].Row["chat_metadata"] = encoded(meta)
	}
	prior := fields{}
	for _, key := range storySlots {
		if meta[key] != nil {
			prior[key] = meta[key]
		}
	}
	children := t.children()
	for leaf := t[0].Next; leaf != 0; leaf = t[leaf].Next {
		var next fields
		for _, i := range children[t[leaf].Parent] {
			n := t[i]
			current := n.macroState()
			extra := fields{}
			if !n.FullState {
				for key, value := range prior {
					if current[key] == nil {
						extra[key] = value
					}
				}
			}
			if n.ProtectedState && current["dshgoSecretRuntime"] == nil {
				extra["dshgoDirectorProtected"] = encoded(true)
			}
			if len(extra) != 0 {
				if err := n.putMacroState(extra); err != nil {
					return err
				}
			} else if n.FullState && current == nil && len(prior) > 0 {
				// An explicitly empty physical checkpoint also ends inheritance.
				outer, own := fields{}, fields{}
				if !readObject(n.Row["extra"], &outer) || !readObject(outer["dshgo"], &own) {
					return errors.New("tavern/invalid-extra")
				}
				own["tavernState"] = encoded(fields{})
				outer["dshgo"] = encoded(own)
				n.Row["extra"] = encoded(outer)
			}
			if i == leaf {
				next = fields{}
				if !n.FullState {
					maps.Copy(next, prior)
				}
				for _, key := range storySlots {
					if current[key] != nil {
						next[key] = current[key]
					}
				}
			}
		}
		prior = next
	}
	return nil
}
