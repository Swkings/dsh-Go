package tavern

import (
	"path/filepath"
	"testing"
)

func TestLegacyStateSwitch(t *testing.T) {
	for _, local := range []bool{false, true} {
		src := legacyGroupFixture(t)
		fixtureFile(t, filepath.Join(src, "settings.json"), []byte(`{"version":1,"settings":{"stateEnabled":false}}`))
		fixtureFile(t, filepath.Join(src, "characters", "card", "card.json"), []byte(stateTurnCard))
		if local {
			fixtureSQL(t, src, `UPDATE chats SET settings='{"stateEnabled":true}' WHERE id='group'`)
		}
		l, card, id, _ := migrateStory(t, src, "group")
		s := stateRead(t, l, card, id)
		if !s.CanAutomate || s.AutomaticEnabled != local {
			t.Fatal("local setting must override global setting", s)
		}
	}
}
