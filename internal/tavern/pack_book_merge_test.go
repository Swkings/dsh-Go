package tavern

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestMergePackBooks(t *testing.T) {
	legacy := []worldBook{{id: "linked", source: "global"}, {id: "linked", source: "chat"}, {id: "member:card"}}
	bound := []worldBook{{id: "a", Name: "Atlas"}, {id: "b", Name: "Atlas"}}
	want := slices.Concat(legacy, bound)
	if got, err := mergePackBooks(legacy, bound); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("changed book order or rejected repeated legacy links", err)
	}
	if _, err := mergePackBooks(legacy, []worldBook{{id: "member:card"}}); err != errPackBookIdentity {
		t.Fatal("embedded book conflict", err)
	}
	bound[1].id = bound[0].id
	if _, err := mergePackBooks(nil, bound); err != errPackBookIdentity {
		t.Fatal("duplicate bound identity", err)
	}
}

func TestPackBookIdentity(t *testing.T) {
	l, card, chat := directorLibrary(t, directorCardJSON, "")
	legacy, err := l.ImportBook([]byte(`{"entries":{"1":{"uid":1,"constant":true,"content":"LEGACY"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	target := PackTarget{Kind: "global"}
	binding := addBound(t, l, target, boundFixture(t, l, "atlas", "PACK_LORE", `{"findRegex":"unused","placement":[2]}`))
	// A migrated stable ID can coincide with an independently stored local book.
	s := testPackStore(t, l.dir)
	if _, err := s.db.Exec(`UPDATE gameplay_source_ids SET stable_id=?
		WHERE binding_id=? AND kind='lorebook' AND entry_local_id=''`, legacy, binding); err != nil {
		t.Fatal(err)
	}
	if err := l.UseBook(card, chat, legacy, true); err != nil {
		t.Fatal(err)
	}
	room := PackTarget{Kind: "chat", CardID: card, ChatID: chat}
	selected, err := l.Bindings(room)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want bool) {
		t.Helper()
		view, err := l.PreviewBindings(room, selected.Token, nil)
		if err != nil || view.Composition == nil || view.Composition.BookConflict != want {
			t.Fatal("preview differs from generation", err)
		}
	}
	check(true)
	model, requests := promptModel(t)
	send := func() error {
		_, err := l.Generate(t.Context(), card, chat, "ask", model, Channel{}, func(string) {})
		return err
	}
	if err := send(); err != errPackBookIdentity || len(requests) != 0 {
		t.Fatal("identity conflict reached generation", err)
	}
	state, err := l.RunDirector(t.Context(), card, chat, model)
	if err != nil || state.Failure != errPackBookIdentity.Error() || state.Output != nil || len(requests) != 0 {
		t.Fatal("identity conflict reached the director model", state.Failure, err)
	}
	if err := l.UseBook(card, chat, legacy, false); err != nil {
		t.Fatal(err)
	}
	check(false)
	if err := send(); err != nil || !strings.Contains(string(encoded(<-requests)), "PACK_LORE") {
		t.Fatal("inactive legacy book interfered with the pack", err)
	}
	off := false
	editBound(t, l, target, PackEdit{Kind: "setEnabled", BindingID: binding, Enabled: &off})
	if err := l.UseBook(card, chat, legacy, true); err != nil {
		t.Fatal(err)
	}
	if err := send(); err != nil || !strings.Contains(string(encoded(<-requests)), "LEGACY") {
		t.Fatal("inactive pack interfered with the legacy book", err)
	}
}
