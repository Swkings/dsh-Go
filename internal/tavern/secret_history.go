package tavern

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
)

// Physical checkpoints retain only the aggregate. A portable ledger can
// prove neither a same-chat bind receipt nor a right to release any fact.
type secretHistory struct {
	Valid    bool
	Bindings int
}

func readSecretHistory(raw json.RawMessage) *secretHistory {
	if raw == nil {
		return nil
	}
	registry, _ := storyJSON(raw).(storyObject)
	rows, ok := registry["bindings"].([]any)
	if !ok || !storyVersionOne(registry["version"]) {
		return &secretHistory{}
	}
	ids, keys := map[string]bool{}, map[string]bool{}
	for _, row := range rows {
		binding, _ := row.(storyObject)
		id, _ := binding["bindingId"].(string)
		key, _ := binding["bindingKey"].(string)
		if ids[id] || keys[key] || !validSecretBinding(binding) {
			return &secretHistory{}
		}
		ids[id], keys[key] = true, true
	}
	return &secretHistory{Valid: true, Bindings: len(rows)}
}

func validSecretBinding(b storyObject) bool {
	for _, field := range []string{
		"bindingId", "bindingKey", "slotId", "entityId", "path", "definitionFingerprint", "valueHash", "sourceNodeId",
		"inputSourceFingerprint", "boundNodeId", "beforeStateFingerprint", "afterStateFingerprint",
		"generationInvocationId", "bindReceiptId", "proposalRunId", "characterId",
	} {
		if text, _ := b[field].(string); text == "" {
			return false
		}
	}
	path, issue := stateTokens(b["path"])
	index, ok := stateNativeInt(b["proposalIndex"])
	if issue != nil || len(path) == 0 || b["valueType"] != "string" || !storyVersionOne(b["policyVersion"]) || !ok || index < 0 {
		return false
	}
	var identity any = []any{b["slotId"], b["entityId"]}
	if raw, present := b["executionSource"]; present {
		source, _ := raw.(storyObject)
		switch source["kind"] {
		case "legacy":
		case "pack":
			installed, _ := source["installedPackId"].(string)
			binding, _ := source["bindingId"].(string)
			epoch, ok := stateNativeInt(source["onceEpoch"])
			if installed == "" || binding == "" || !ok || epoch < 0 {
				return false
			}
			// onceEpoch resets once-only rules, never an existing slot.
			identity = storyObject{"kind": "pack", "installedPackId": installed, "bindingId": binding, "slotId": b["slotId"], "entityId": b["entityId"]}
		default:
			return false
		}
	}
	var canonical strings.Builder
	writeStoryCanonical(&canonical, identity)
	return b["bindingKey"] == fmt.Sprintf("%x", sha256.Sum256([]byte(canonical.String())))
}

func (t tree) secretHistory(leaf int) *secretHistory {
	for i := leaf; ; i = t[i].Parent {
		n := t[i]
		var saved fields
		if i == 0 {
			json.Unmarshal(n.Row["chat_metadata"], &saved)
		} else {
			saved = n.macroState()
		}
		if raw := saved["dshgoSecretRuntime"]; raw != nil {
			return readSecretHistory(raw)
		}
		if n.SecretHistory != nil {
			return n.SecretHistory
		}
		if n.protected(saved) {
			return &secretHistory{}
		}
		if i == 0 || n.FullState {
			return nil
		}
	}
}
