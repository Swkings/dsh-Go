package tavern

import (
	"encoding/json"
	"slices"
)

const packRuntimeKey = "dshgoPackRuntime"

type packWorldEntry struct {
	source packWorldSource
	row    storyObject
}

// Dart's empty-chat checkpoint carries world info and binding identity only.
// Rule/event ledgers belong to physical nodes and cannot start in metadata.
func packWorldHeader(raw json.RawMessage) json.RawMessage {
	root, _ := storyJSON(raw).(storyObject)
	bindings, _ := root["bindings"].(storyObject)
	if !storyVersionOne(root["v"]) || bindings == nil {
		return raw
	}
	for _, value := range bindings {
		row, _ := value.(storyObject)
		for key := range row {
			switch key {
			case "installedPackId", "onceEpoch", "worldInfo":
			default:
				delete(row, key)
			}
		}
	}
	return encoded(storyObject{"v": 1, "bindings": bindings})
}

// Only loaded paths are validated. One bad required entry blocks its
// binding, without repairing the carrier or affecting another binding.
func (t *worldTimers) loadPackWorld(raw json.RawMessage, items []*worldItem, dryRun bool) {
	t.pack, _ = storyJSON(raw).(storyObject)
	if raw == nil {
		t.pack = storyObject{"v": 1, "bindings": storyObject{}}
	}
	bindings, _ := t.pack["bindings"].(storyObject)
	bad := map[string]bool{}
	for _, item := range items {
		p := item.pack
		if p == nil || bad[p.source.bindingID] {
			continue
		}
		code := "pack_runtime_shape"
		if storyVersionOne(t.pack["v"]) && bindings != nil {
			p.row, code = readPackWorld(bindings, p.source)
		}
		if code != "" {
			bad[p.source.bindingID] = true
			if !slices.Contains(t.state.packIssues, code) {
				t.state.packIssues = append(t.state.packIssues, code)
			}
		}
	}
	for _, item := range items {
		if item.pack == nil {
			continue
		}
		if bad[item.pack.source.bindingID] {
			item.failed = true
		} else if !dryRun {
			t.checkPackTimers(item)
		}
	}
}

func readPackWorld(bindings storyObject, source packWorldSource) (storyObject, string) {
	raw, exists := bindings[source.bindingID]
	if !exists {
		return nil, ""
	}
	row, _ := raw.(storyObject)
	epoch, ok := storyInt(row["onceEpoch"])
	if row["installedPackId"] != source.installedPackID || !ok || epoch > int64(source.onceEpoch) {
		return nil, "pack_runtime_identity"
	}
	if epoch < int64(source.onceEpoch) {
		return nil, ""
	}
	const shape = "pack_world_info_shape"
	for i, key := range []string{"worldInfo", "entries", source.resourceLocalID, source.entryLocalID} {
		raw, exists := row[key]
		if !exists {
			return nil, ""
		}
		row, ok = raw.(storyObject)
		if !ok {
			if i == 0 {
				return nil, "pack_runtime_worldInfo"
			}
			return nil, shape
		}
	}
	if n, exists := row["matches"]; exists {
		if _, ok := storyInt(n); !ok {
			return nil, shape
		}
	}
	if n, exists := row["lastMessageCount"]; exists {
		count, _ := n.(json.Number)
		if _, err := count.Int64(); err != nil {
			return nil, shape
		}
	}
	for _, kind := range []string{"sticky", "cooldown"} {
		if raw, exists := row[kind]; exists {
			timer, _ := raw.(storyObject)
			_, start := timer["start"]
			_, end := timer["end"]
			if !start || !end {
				return nil, shape
			}
		}
	}
	return row, ""
}

func packChild(row storyObject, key string) storyObject {
	if row[key] == nil {
		row[key] = storyObject{}
	}
	return row[key].(storyObject)
}

func (t *worldTimers) packEntry(source packWorldSource) storyObject {
	row := packChild(t.pack["bindings"].(storyObject), source.bindingID)
	epoch, ok := storyInt(row["onceEpoch"])
	if !ok || epoch < int64(source.onceEpoch) {
		// A newer epoch discards all prior consumption only on admission.
		delete(row, "rules")
		delete(row, "events")
		delete(row, "worldInfo")
		row["installedPackId"], row["onceEpoch"] = source.installedPackID, source.onceEpoch
	}
	for _, key := range []string{"worldInfo", "entries", source.resourceLocalID, source.entryLocalID} {
		row = packChild(row, key)
	}
	return row
}

// The pack delta travels with the private world candidate until state and
// event settlement complete. Its only durable home is the node snapshot,
// never the ST terminal timer metadata shared by a JSONL document.
func (s *worldState) publishPack(n *node, header bool) error {
	if s == nil || s.packRuntime == nil {
		return nil
	}
	if !header {
		return n.putMacroState(fields{packRuntimeKey: s.packRuntime})
	}
	meta := fields{}
	if !readObject(n.Row["chat_metadata"], &meta) {
		return errPackInvalid
	}
	meta[packRuntimeKey] = s.packRuntime
	n.Row["chat_metadata"] = encoded(meta)
	return nil
}
