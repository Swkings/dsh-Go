package tavern

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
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

func (t tree) loadLegacyStories(ctx context.Context, db *sql.DB, chat oldChat, meta fields) error {
	// Inspect every physical branch before translating any binding IDs. A
	// different swipe can have adopted a different version of the same pack.
	seen := map[string]bool{}
	protected := make([]bool, len(t))
	for i, n := range t {
		state := meta
		if i != 0 {
			state = n.macroState()
		}
		protected[i] = protected[n.Parent] || n.protected(state)
		if protected[i] || state[packConfigKey] == nil || state[storyKey] == nil || state["dshgoStateRuntime"] != nil || state[eventKey] != nil {
			continue
		}
		var id string
		if json.Unmarshal(state[packConfigKey], &id) != nil || len(id) != sha256.Size*2 || seen[id] {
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
