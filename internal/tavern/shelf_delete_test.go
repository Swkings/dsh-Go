package tavern

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDeleteChatRecords(t *testing.T) {
	l, card, original := searchChat(t, deleteHistory)
	edited, err := l.New(card, "", deleteHistory)
	if err != nil {
		t.Fatal(err)
	}
	discard, err := l.DeleteFrom(card, edited.ID, 3)
	if err != nil {
		t.Fatal(err)
	}
	other, err := l.New(card, "", deleteHistory)
	if err != nil {
		t.Fatal(err)
	}
	keep, err := l.DeleteFrom(card, other.ID, 3)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.DeleteChat(card, "../"+original.ID); err == nil || err.Error() != "tavern/invalid-id" {
		t.Fatal(err)
	}
	for _, chat := range []Chat{original, edited} {
		if err = l.DeleteChat(card, chat.ID); err != nil {
			t.Fatal(err)
		}
		if _, err = l.Open(card, chat.ID); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		if _, err = l.Original(card, chat.ID); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		if _, err = l.Export(card, chat.ID); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		if err = l.DeleteChat(card, chat.ID); !errors.Is(err, errChatMissing) {
			t.Fatal(err)
		}
	}
	if _, err = l.UndoDeleteFrom(card, edited.ID, discard.Token); !errors.Is(err, errDeletionUnavailable) {
		t.Fatal(err)
	}
	if _, err = l.UndoDeleteFrom(card, other.ID, keep.Token); err != nil {
		t.Fatal(err)
	}
	reopened := Library{dir: l.dir}
	shelf, err := reopened.Shelf()
	if err != nil || len(shelf) != 1 || len(shelf[0].Chats) != 1 || shelf[0].Chats[0].ID != other.ID {
		t.Fatal(shelf, err)
	}
}

func TestDeleteCharacterGroupAndBusy(t *testing.T) {
	l, host, group := groupTurnFixture(t, "manual")
	actor := group.Group.Members[1].CharacterID
	single, err := l.New(actor, "", deleteHistory)
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := l.DeleteFrom(actor, single.ID, 3)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := l.NewGroup(host, "", Group{Title: "Empty", Activation: "manual", MaxSpeakersPerTurn: 1}, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{actor, single.ID}, {host, group.ID}} {
		run, err := l.beginModelTurn(pair[0], pair[1])
		if err != nil {
			t.Fatal(err)
		}
		if err = l.DeleteChat(pair[0], pair[1]); !errors.Is(err, errShelfBusy) {
			t.Fatal(err)
		}
		if err = l.DeleteCharacter(actor); !errors.Is(err, errShelfBusy) {
			t.Fatal(err)
		}
		run.end()
	}
	if err = l.DeleteCharacter(host); !errors.Is(err, errHostInUse) {
		t.Fatal(err)
	}
	if err = l.DeleteChat(host, group.ID); err != nil {
		t.Fatal(err)
	}
	if err = l.DeleteCharacter(host); !errors.Is(err, errHostInUse) {
		t.Fatal(err)
	}
	run, err := l.beginModelTurn(host, empty.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.DeleteCharacter(actor); err != nil {
		t.Fatal(err)
	}
	run.end()
	if _, err = os.Lstat(filepath.Join(l.dir, actor)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if _, err = l.UndoDeleteFrom(actor, single.ID, deleted.Token); !errors.Is(err, errDeletionUnavailable) {
		t.Fatal(err)
	}
	if err = l.DeleteCharacter(actor); err != nil {
		t.Fatal(err)
	}
	if err = l.DeleteChat(host, empty.ID); err != nil {
		t.Fatal(err)
	}
	if err = l.DeleteCharacter(host); err != nil {
		t.Fatal(err)
	}
	reopened := Library{dir: l.dir}
	if err = reopened.DeleteCharacter(host); err != nil {
		t.Fatal(err)
	}
	shelf, err := reopened.Shelf()
	if err != nil || len(shelf) != 2 {
		t.Fatal(shelf, err)
	}
}

func TestDeleteCharacterMigratedMember(t *testing.T) {
	l := Library{dir: t.TempDir()}
	source := legacyGroupFixture(t)
	ctx := t.Context()
	preview, err := l.Preview(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.Confirm(ctx, preview.ID); err != nil {
		t.Fatal(err)
	}
	host, actor := legacyID("card", "card"), legacyID("card", "actor")
	group := legacyID("chat", "group")
	before, err := l.Open(host, group)
	if err != nil {
		t.Fatal(err)
	}
	original, err := l.Original(host, group)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(l.dir, host, group+".tree")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.Replace(data, []byte(`"members":`), []byte(`"futureGroup":true,"members":`), 1)
	data = bytes.Replace(data, []byte(`"SpeakerID":`), []byte(`"futureRow":true,"SpeakerID":`), 1)
	fixtureFile(t, path, data)
	stale, err := l.Preview(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.DeleteCharacter(actor); err != nil {
		t.Fatal(err)
	}
	if err = l.Confirm(ctx, stale.ID); !errors.Is(err, errStale) {
		t.Fatal(err)
	}
	reopened := Library{dir: l.dir}
	got, err := reopened.Open(host, group)
	if err != nil || got.Group == nil || !slices.Equal(got.Group.Members, before.Group.Members[:1]) || !slices.Equal(before.Messages, got.Messages) || got.Branches[2].SpeakerID != actor {
		t.Fatal(got, err)
	}
	if raw, err := os.ReadFile(path); err != nil || !bytes.Contains(raw, []byte(`"futureGroup":true`)) || !bytes.Contains(raw, []byte(`"futureRow":true`)) {
		t.Fatal("lost group extension or row", err)
	}
	if raw, err := l.Original(host, group); err != nil || !bytes.Equal(raw, original) {
		t.Fatal("changed original", err)
	}
	if _, err = os.Stat(filepath.Join(source, "characters", "actor", "original.json")); err != nil {
		t.Fatal(err)
	}
	if err = l.DeleteCharacter(host); !errors.Is(err, errHostInUse) {
		t.Fatal(err)
	}
	d, err := l.DeleteFrom(host, group, before.Branches[2].Node)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.DeleteChat(host, group); err != nil {
		t.Fatal(err)
	}
	again, err := l.Preview(ctx, source)
	if err != nil || again.Cards != 1 || again.Chats != 1 {
		t.Fatal(again, err)
	}
	if err = l.Confirm(ctx, again.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = l.UndoDeleteFrom(host, group, d.Token); !errors.Is(err, errDeletionUnavailable) {
		t.Fatal(err)
	}
}

func TestDeleteShelfStorageRollback(t *testing.T) {
	l, host, group := groupTurnFixture(t, "manual")
	actor := group.Group.Members[0].CharacterID
	other, err := l.NewGroup(host, "", *group.Group, false)
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{filepath.Join(l.dir, host, group.ID+".tree"), filepath.Join(l.dir, host, other.ID+".tree")}
	slices.Sort(paths)
	before, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	// The second group header is readable, but replacing its corrupt body
	// must fail and roll back the preceding group without touching the card.
	corrupt, err := os.ReadFile(paths[1])
	if err != nil {
		t.Fatal(err)
	}
	fixtureFile(t, paths[1], corrupt[:len(corrupt)-1])
	if err = l.DeleteCharacter(actor); !errors.Is(err, errShelfStorage) {
		t.Fatal(err)
	}
	if after, err := os.ReadFile(paths[0]); err != nil || !bytes.Equal(before, after) {
		t.Fatal("roster not restored", err)
	}
	if _, err = l.card(actor); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(paths[0], paths[0]+".keep"); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(paths[0], 0700); err != nil {
		t.Fatal(err)
	}
	id := filepath.Base(paths[0])
	id = id[:len(id)-len(".tree")]
	if err = l.DeleteChat(host, id); !errors.Is(err, errShelfStorage) {
		t.Fatal(err)
	}
	if _, err = l.Original(host, id); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteShelfRejectsSymlink(t *testing.T) {
	l, card, chat := searchChat(t, deleteHistory)
	if err := os.Symlink(filepath.Join(l.dir, card), filepath.Join(l.dir, "ALIAS")); err != nil {
		t.Skip(err)
	}
	if err := l.DeleteChat("ALIAS", chat.ID); !errors.Is(err, errShelfStorage) {
		t.Fatal(err)
	}
	if err := l.DeleteCharacter("ALIAS"); !errors.Is(err, errShelfStorage) {
		t.Fatal(err)
	}
	if text, err := l.Original(card, chat.ID); err != nil || string(text) != deleteHistory {
		t.Fatal(err)
	}
}
