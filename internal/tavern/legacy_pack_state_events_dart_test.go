package tavern

import (
	"bytes"
	"testing"
)

func migrateDartStateEvents(t *testing.T, dir string, archive []byte, bindings, cargo int, withStory bool) {
	t.Helper()
	// Old public-looking audits are not proofs of an authorized local action.
	fixtureSQL(t, dir, `UPDATE nodes SET extra=json_set(extra,
		'$.dshgo.directorEventEffects',json('[{"type":"notice","text":"private-old-notice"}]'),
		'$.dshgo.directorEventIssues',json('[{"code":"private_old_issue"}]'))
		WHERE json_type(extra,'$.dshgo.tavernState.dshgoPackRuntime')='object'`)
	if withStory {
		fixtureSQL(t, dir, `UPDATE nodes SET extra=json_set(extra,
			'$.dshgo.storyEffects',json('[{"type":"notice","text":"private-old-story"}]'),
			'$.dshgo.storyIssues',json('[{"code":"private_old_chapter"}]'))
			WHERE json_type(extra,'$.dshgo.tavernState.dshgoStoryRuntime')='object'`)
	}
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	installed, err := l.ImportPack(t.Context(), archive)
	if err != nil {
		t.Fatal(err)
	}
	p, err := l.Preview(t.Context(), dir)
	if err != nil || p.EnabledBindings != bindings {
		t.Fatal("missing bindings", err)
	}
	if err = l.ConfirmMigration(t.Context(), p.ID, true); err != nil {
		t.Fatal(err)
	}
	shelf, err := l.Shelf()
	if err != nil || len(shelf) != 1 || len(shelf[0].Chats) != 1 {
		t.Fatal("migration failed", err)
	}
	card, id := shelf[0].Card.ID, shelf[0].Chats[0].ID
	path, err := l.path(card, id)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	leaf := doc.leaf()
	state, ok := doc.savedPackState(leaf)
	if !ok || state == nil || state.snapshot.LegacyCheck == "" || state.events == nil || len(state.events.handlers) != 3*bindings ||
		state.snapshot.Bindings[0].InstalledPackID != installed.Version.Ref.InstalledPackID {
		t.Fatal("event source or ledger not attested")
	}
	if prior := doc[leaf].Parent; doc.storyState(prior)[packRuntimeKey] == nil {
		t.Fatal("lost the first turn")
	} else if _, ok := doc.savedPackState(prior); ok {
		t.Fatal("a pending prompt was adopted")
	}
	before, err := l.Director(card, id)
	if err != nil || before.Enabled || before.PackStateEventsEnabled || before.PackPromptsEnabled ||
		!before.PackStateEventsAvailable || before.Events["handlers"] != 0 || before.Events["fired"] != bindings || before.Events["pending"] != 0 {
		t.Fatal("migration did not separate historical events and local authority", err)
	}
	assertEventState(t, l, card, id, cargo)
	granted := grantOrdinaryEvents(t, l, card, id)
	if granted.Events["handlers"] != 2*bindings || !granted.PackPromptsAvailable || granted.PackPromptsEnabled {
		t.Fatal("unexpected prompt authority")
	}
	prompts, err := l.SetDirectorPackPrompts(card, id, true, granted.PackPromptsRegistry)
	if err != nil || prompts.Events["handlers"] != 3*bindings || prompts.Events["pending"] != 0 {
		t.Fatal("fresh grant admitted an old queue or failed to enable the registry", err)
	}
	v := assertEventState(t, l, card, id, cargo)
	edit, err := l.SetStateValue(card, id, v.Revision, "/cargo", "90")
	if err != nil || !edit.Applied || !stateEqual(edit.Snapshot.Values, storyObject{"cargo": 90, "locked": 7}) {
		t.Fatal("state rule repeated on adoption", err)
	}
	after, err := l.Director(card, id)
	if err != nil || after.Events["fired"] != bindings || after.Events["consumed"] != before.Events["consumed"] {
		t.Fatal("event history forgotten", err)
	}
	revoked, err := l.SetDirectorPackStateEvents(card, id, false, "")
	if err != nil || revoked.PackStateEventsEnabled || revoked.PackPromptsEnabled || revoked.Events["fired"] != bindings || revoked.Events["consumed"] != before.Events["consumed"] {
		t.Fatal("revocation retained authority or reset the ledger", err)
	}
	views := []DirectorState{before, granted, prompts, after, revoked}
	if withStory {
		for _, view := range views {
			if view.Story["historical"] != true || view.Story["currentActId"] != "sea" || !stateEqual(view.Story["actTurns"], 1) {
				t.Fatal("lost the original chapter or advanced it on a grant or a state edit")
			}
		}
		prior := doc[leaf].Parent
		if _, trusted := doc.savedPackStory(prior); trusted || doc.storyState(prior)[storyKey] == nil {
			t.Fatal("previous chapter with old pending prompts was trusted or lost")
		}
	}
	raw, err := l.Export(card, id)
	if err != nil || !bytes.Contains(raw, []byte("private-old-notice")) || withStory && !bytes.Contains(raw, []byte("private-old-story")) {
		t.Fatal("original audit lost", err)
	}
	out := encoded(views)
	if bytes.Contains(out, []byte("private")) || bytes.Contains(out, []byte("{{user}}")) {
		t.Fatal("unverified old audit reached panel")
	}
}
