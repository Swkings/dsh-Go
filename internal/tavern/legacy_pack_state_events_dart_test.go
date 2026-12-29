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
		WHERE depth=(SELECT max(depth) FROM nodes)`)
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
	} else if _, ok := doc.savedPackState(prior); !ok || doc[prior].LegacyPromptCheck == "" || len(doc[prior].PackPromptProof) != 0 {
		t.Fatal("previous turn not verified separately from prompt consent")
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
		if _, trusted := doc.savedPackStory(prior); !trusted || doc.storyState(prior)[storyKey] == nil {
			t.Fatal("lost chapter accompanying the old pending queue")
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
	undo, err := l.DeleteFrom(card, id, leaf)
	if err != nil {
		t.Fatal(err)
	}
	confirmDartQueue(t, l, card, id, bindings, leaf, undo.Token)
}

func confirmDartQueue(t *testing.T, l *Library, card, id string, count, leaf int, undo string) {
	t.Helper()
	initial, err := l.Director(card, id)
	if err != nil || initial.LegacyEventPrompts != count || initial.Events["pending"] != 0 || initial.Events["fired"] != count || bytes.Contains(encoded(initial), []byte("{{user}}")) {
		t.Fatal("expected verified history, no prompt consent", err)
	}
	if _, err := l.LegacyEventPrompts(card, id); err != errPackPromptsUnavailable {
		t.Fatal("inactive preview", err)
	}
	if _, err := l.SetDirector(card, id, true, 100); err != nil {
		t.Fatal(err)
	}
	grantOrdinaryEvents(t, l, card, id)
	if _, err := l.LegacyEventPrompts(card, id); err != errPackPromptsUnavailable {
		t.Fatal("missing prompt grant", err)
	}
	ready := allowPackPrompts(t, l, card, id)
	if ready.Events["pending"] != 0 || ready.LegacyEventPrompts != count {
		t.Fatal("ordinary grant adopted history")
	}
	q, err := l.LegacyEventPrompts(card, id)
	if err != nil || q.Revision == "" || len(q.Prompts) != count {
		t.Fatal("missing legacy prompt review", err)
	}
	for _, text := range q.Prompts {
		if text != "next {{user}}" {
			t.Fatal("not the original literal")
		}
	}
	run, err := l.beginModelTurn(card, id)
	if err != nil {
		t.Fatal(err)
	}
	staged, prepErr := run.prepareState("normal")
	_, busyErr := l.AdoptLegacyEventPrompts(card, id, q.Revision)
	run.end()
	if prepErr != nil || staged == nil || staged.packEvents != nil || busyErr != errShelfBusy {
		t.Fatal("review affected an in-flight turn", prepErr, busyErr)
	}
	if _, err := l.UndoDeleteFrom(card, id, undo); err != nil {
		t.Fatal(err)
	}
	if _, err := l.AdoptLegacyEventPrompts(card, id, q.Revision); err != errPackPromptsUnavailable {
		t.Fatal("review escaped to the already consumed branch", err)
	}
	if _, err := l.DeleteFrom(card, id, leaf); err != nil {
		t.Fatal(err)
	}
	if _, err := l.AdoptLegacyEventPrompts(card, id, q.Revision); err != errPackPromptsStale {
		t.Fatal("stale branch review accepted", err)
	}
	q, err = l.LegacyEventPrompts(card, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.AdoptLegacyEventPrompts(card, id, ""); err != errPackPromptsStale {
		t.Fatal("review required", err)
	}
	if _, err := l.SetDirectorPackPrompts(card, id, false, ""); err != nil {
		t.Fatal(err)
	}
	allowPackPrompts(t, l, card, id)
	if _, err := l.AdoptLegacyEventPrompts(card, id, q.Revision); err != errPackPromptsStale {
		t.Fatal("reused a revoked review", err)
	}
	q, err = l.LegacyEventPrompts(card, id)
	if err != nil {
		t.Fatal(err)
	}
	authorized, err := l.AdoptLegacyEventPrompts(card, id, q.Revision)
	if err != nil || authorized.LegacyEventPrompts != 0 || authorized.Events["pending"] != count || bytes.Contains(encoded(authorized), []byte("{{user}}")) {
		t.Fatal("wrong authorization", err)
	}
	if _, err := l.AdoptLegacyEventPrompts(card, id, q.Revision); err != errPackPromptsUnavailable {
		t.Fatal("reusable review", err)
	}
	if short := eventStep(t, l, card, id, "length", true); short.Events["pending"] != count || short.LegacyEventPrompts != 0 {
		t.Fatal("partial reply lost or duplicated the queue")
	}
	if got := eventStep(t, l, card, id, "stop", true); got.Events["pending"] != 0 || got.Events["consumed"] != initial.Events["consumed"] {
		t.Fatal("missing delivery or proposal replayed")
	}
	doc, _ := storyBranch(t, l, card, id)
	rows, _ := storyJSON(doc[packRuntimeKey]).(storyObject)["bindings"].(storyObject)
	for _, raw := range rows {
		events := raw.(storyObject)["events"].(storyObject)
		if !stateEqual(events["pendingPrompts"], []any{}) {
			t.Fatal("a sent prompt was not removed")
		}
	}
	eventStep(t, l, card, id, "stop", false)
}
