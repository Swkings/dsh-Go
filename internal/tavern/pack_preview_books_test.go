package tavern

import (
	"path/filepath"
	"testing"
)

func TestPackPreviewBooksGroup(t *testing.T) {
	l, host, chat := groupTurnFixture(t, "manual")
	defer l.Close()
	group, err := l.roster(chat.Group)
	if err != nil {
		t.Fatal(err)
	}
	v := boundFixture(t, l, "scope", "lore", `{"findRegex":"unused","placement":[2]}`)
	tx, err := testPackStore(t, l.dir).db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// Identity checks need only the manifest in the proposal's transaction.
	if _, err := tx.Exec("UPDATE gameplay_pack_versions SET original_zip=x'00'"); err != nil {
		t.Fatal(err)
	}
	snapshot := func(scope PackScope, id string) PackSnapshot {
		return PackSnapshot{Scope: scope, Bindings: []PackBinding{{
			BindingID: scope.TargetID, PackRef: v.Ref, Enabled: true,
			SourceMap: []PackSource{{Kind: "lorebook", ResourceLocalID: "world", StableID: id}},
		}}}
	}
	muted := group.Members[2].CharacterID
	member := snapshot(PackScope{"character", muted}, "same")
	owner := snapshot(PackScope{"character", host}, "same")
	room := snapshot(PackScope{"chat", chat.ID}, "other")
	// A missing link with an unrelated ID cannot block this preview.
	header := tree{{Books: &[]string{embeddedBook, "MISSING"}}}
	check := func(want bool) {
		t.Helper()
		got, err := l.previewPackBooks(tx, host, header, group, []PackSnapshot{member, room, owner})
		if err != nil || got != want {
			t.Fatalf("expected conflict=%t, got %t, %v", want, got, err)
		}
	}
	check(false) // The host is outside the roster.
	room.Bindings[0].SourceMap[0].StableID = "same"
	member.Bindings[0].Enabled = false
	check(true) // Director only.
	member.Bindings[0].Enabled = true
	owner.Bindings[0].Removed = true
	check(true) // Group only.
	room.Issues = []storyObject{{"code": "version_unavailable", "bindingId": chat.ID}}
	check(false)
	owner.Bindings[0].Removed = false
	owner.Bindings[0].SourceMap[0].StableID = muted + ":card"
	member.Bindings[0].SourceMap[0].StableID = host + ":card"
	check(false)
	member.Bindings[0].SourceMap[0].StableID = muted + ":card"
	check(true) // Muting a member does not remove the embedded book.
	header[0].Books = &[]string{}
	check(false)
	header[0].Books = nil
	check(true)
	if _, err := tx.Exec(`UPDATE gameplay_pack_versions SET manifest_raw='{"resources":[]}'`); err != nil {
		t.Fatal(err)
	}
	check(false) // The saved catalog outside this transaction still has books.
}

func TestPackPreviewBooksProposal(t *testing.T) {
	l, host, id := directorLibrary(t, directorCardJSON, "")
	s := testPackStore(t, l.dir)
	v := installBindingPack(t, s, "first", `[{"kind":"lorebook","localId":"book","path":"wi"}]`,
		packCodecFile{"wi", `{"entries":{}}`})
	installBindingPack(t, s, "other", `[{"kind":"asset","localId":"book","path":"a"}]`, packCodecFile{"a", "asset"})
	target := PackTarget{Kind: "chat", CardID: host, ChatID: id}
	saved := editBound(t, l, target, PackEdit{Kind: "create", ClientKey: "draft", PackRef: &v.Ref})
	binding := saved.Bindings[0].BindingID
	linked, err := l.ImportBook([]byte(`{"entries":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE gameplay_source_ids SET stable_id=? WHERE binding_id=?", linked, binding); err != nil {
		t.Fatal(err)
	}
	path, err := l.path(host, id)
	if err != nil {
		t.Fatal(err)
	}
	check := func(conflict bool, wantErr error, edits ...PackEdit) {
		t.Helper()
		tx, err := s.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		draft, err := updatePackScope(tx, PackScope{"chat", id}, saved.Token, "preview", edits, true)
		if err != nil {
			t.Fatal(err)
		}
		chat, err := readTree(path)
		if err != nil {
			t.Fatal(err)
		}
		got, err := l.previewPackBooks(tx, host, chat, nil, []PackSnapshot{draft.Snapshot})
		if err != wantErr || got != conflict {
			t.Fatalf("expected conflict=%t, %v, got %t, %v", conflict, wantErr, got, err)
		}
	}
	check(false, nil)
	if err := l.UseBook(host, id, linked, true); err != nil {
		t.Fatal(err)
	}
	check(true, nil)
	check(false, nil, PackEdit{Kind: "selectVersion", BindingID: binding, PackVersion: "other"})
	check(false, nil, PackEdit{Kind: "remove", BindingID: binding})
	check(true, nil) // A proposal cannot alter the saved selection.
	if err := save(filepath.Join(l.dir, "lorebooks", linked+".json"), []byte("damaged")); err != nil {
		t.Fatal(err)
	}
	check(false, errBook)
	check(false, nil, PackEdit{Kind: "setEnabled", BindingID: binding, Enabled: new(false)})
}
