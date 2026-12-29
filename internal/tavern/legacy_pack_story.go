package tavern

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"slices"
)

// The original identifier covers the Dart configuration, not the
// smaller local projection. Store its checksum separately in the private tree.
type legacyPackStory struct {
	Snapshot packStorySnapshot
	Check    string
}

func (s legacyPackStory) matches(id string) bool {
	return hex.EncodeToString(s.Snapshot.Sources[:]) == id && s.Snapshot.configID() == s.Check
}

func (m *migration) loadLegacyConfigs(ctx context.Context, db *sql.DB, t tree, chat oldChat, meta fields) error {
	// Inspect every physical branch before translating any binding IDs. A
	// different swipe can have adopted a different version of the same pack.
	seen := map[string]bool{}
	states := map[string]bool{}
	protected := make([]bool, len(t))
	for i, n := range t {
		state := meta
		if i != 0 {
			state = n.macroState()
		}
		protected[i] = protected[n.Parent] || n.protected(state)
		if protected[i] || state[packConfigKey] == nil || state[eventKey] != nil {
			continue
		}
		var id string
		if json.Unmarshal(state[packConfigKey], &id) != nil || len(id) != sha256.Size*2 {
			continue
		}
		vars, _ := storyJSON(state["messageVariables"]).(storyObject)
		if _, hasState := vars["dshgo"]; state[storyKey] == nil || hasState {
			if t[0].Group != nil || state["messageVariables"] == nil || len(m.migratedBindings) == 0 {
				continue
			}
			if !states[id] {
				states[id] = true
				if err := m.loadLegacyPackState(ctx, db, t, id, chat); err != nil {
					return err
				}
			}
			// The configuration covers declarations, not the separate audit
			// text. A local state edit can replace this ID but keep that text.
			t[i].LegacyStoryAudit = t[0].PackStates[id].Story != nil
			t[i].LegacyPackEventAudit = slices.ContainsFunc(t[0].PackStates[id].Bindings, func(d packStateDeclaration) bool {
				return d.EventRules != nil
			})
			continue
		}
		if seen[id] || state["dshgoStateRuntime"] != nil {
			continue
		}
		seen[id] = true
		s, ok, err := readLegacyPackConfig(ctx, db, id, chat, t[0].Group != nil)
		if err != nil {
			return err
		}
		if ok {
			if t[0].LegacyStories == nil {
				t[0].LegacyStories = map[string]legacyPackStory{}
			}
			t[0].LegacyStories[id] = legacyPackStory{Snapshot: s, Check: s.configID()}
		}
	}
	return nil
}
