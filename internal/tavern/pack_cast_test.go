package tavern

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

const castOriginal = "\ufeff" + `{ "spec":"chara_card_v3", "spec_version":"3.9",
	"foreign":{"kept":9007199254740993}, "data":{"name":"Resource child","extensions":{"raw":false}} }` + "\r\n"

func installedCast(t *testing.T, l *Library) PackVersion {
	t.Helper()
	raw := packCodecZIP(t,
		packCodecFile{packRoot, `{"formatVersion":1,"packId":"cast","packVersion":"one",
			"dshgo":{"cast":[{"id":"same","card":{"name":"Manifest child"}}]},
			"resources":[{"localId":"same","kind":"castCard","path":"child.json"},
				{"localId":"asset","kind":"asset","path":"assets/a.txt"}]}`},
		packCodecFile{"child.json", castOriginal},
		packCodecFile{"assets/a.txt", "unselected"},
		packCodecFile{"unlisted.json", castOriginal})
	saved, err := l.ImportPack(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	return saved.Version
}

func TestPackCastImport(t *testing.T) {
	root := t.TempDir()
	l := &Library{dir: root}
	if op, err := l.ReadPackCast("absent", "op"); op != nil || err != nil {
		t.Fatal("empty catalog", op, err)
	}
	v := installedCast(t, l)
	domain := v.Availability.DomainID
	const op = "\ufeffcreate'../../"
	if cards, err := l.Shelf(); err != nil || len(cards) != 0 {
		t.Fatal("installation created characters", err)
	}
	if _, err := l.RemovePack(v.Ref, v.Availability, op); err != nil {
		t.Fatal(err)
	}
	if prior, err := l.ReadPackCast(domain, op); err != nil || prior != nil {
		t.Fatal("removal mistaken for cast import", err)
	}
	if _, err := l.ImportPackCast(v.Ref, "same", "other", op); err != errPackRevision {
		t.Fatal("wrong domain", err)
	}
	for _, id := range []string{"asset", "child.json", "unlisted.json"} {
		if _, err := l.ImportPackCast(v.Ref, id, domain, op); err != errPackMissing {
			t.Fatal("not a castCard local ID", id, err)
		}
	}
	cast, err := l.ImportPackCast(v.Ref, "same", domain, op)
	if err != nil || cast.CharacterID == "" || cast.Ref != v.Ref || cast.OperationID != op ||
		cast.DomainID != domain || cast.LocalCastID != "same" {
		t.Fatal("cast mapping", cast, err)
	}
	files, err := os.ReadDir(filepath.Join(root, cast.CharacterID))
	if err != nil || len(files) != 1 || files[0].Name() != "card" {
		t.Fatal("unexpected files", files, err)
	}
	shelf, err := l.Shelf()
	if err != nil || len(shelf) != 1 || shelf[0].Card.Name != "Resource child" ||
		shelf[0].Card.ID != cast.CharacterID || len(shelf[0].Chats) != 0 {
		t.Fatal("independent character", shelf, err)
	}
	edited := shelf[0].Card
	edited.Name = "Edited on the shelf"
	if err := l.UpdateCard(edited); err != nil {
		t.Fatal(err)
	}
	l = &Library{dir: root}
	if prior, err := l.ReadPackCast(domain, op); err != nil || prior == nil || *prior != cast {
		t.Fatal("missing mapping on restart", prior, err)
	}
	if replay, err := l.ImportPackCast(v.Ref, "same", domain, op); err != nil || replay != cast {
		t.Fatal("replay", replay, err)
	}
	if _, err := l.ImportPackCast(v.Ref, "asset", domain, op); err != errPackOperation {
		t.Fatal("different parameters reused same ID", err)
	}
	if current, err := l.Shelf(); err != nil || len(current) != 1 || current[0].Card.Name != edited.Name {
		t.Fatal("overwrote edits", current, err)
	}
	if raw, format, err := l.ExportCard(cast.CharacterID, true); err != nil || format != "json" || string(raw) != castOriginal {
		t.Fatal("original envelope changed", err)
	}
	if raw, _, err := l.ExportCard(cast.CharacterID, false); err != nil || !bytes.Contains(raw, []byte(`"kept":9007199254740993`)) {
		t.Fatal("unknown data lost", err)
	}
	if raw, _, err := l.PackResource(v.Ref, "same"); err != nil || string(raw) != castOriginal {
		t.Fatal("source changed", err)
	}
	if err := l.DeleteCharacter(cast.CharacterID); err != nil {
		t.Fatal(err)
	}
	if replay, err := l.ImportPackCast(v.Ref, "same", domain, op); err != nil || replay != cast {
		t.Fatal("historical mapping lost", replay, err)
	}
	if current, err := l.Shelf(); err != nil || len(current) != 0 {
		t.Fatal("deleted character restored", err)
	}
	if other, err := l.ImportPackCast(v.Ref, "same", domain, "another"); err != nil || other.CharacterID == cast.CharacterID {
		t.Fatal("new operation must be independent", other, err)
	}
	s := testPackStore(t, root)
	if _, err := s.db.Exec("UPDATE authoring_domain SET domain_id = 'new'"); err != nil {
		t.Fatal(err)
	}
	if replay, err := l.ImportPackCast(v.Ref, "same", domain, op); err != nil || replay != cast {
		t.Fatal("rotating a domain lost a prior receipt", err)
	}
	if _, err := l.ImportPackCast(v.Ref, "same", domain, "fresh"); err != errPackRevision {
		t.Fatal("old domain created a card", err)
	}
}

func TestPackCastInterruptedPublication(t *testing.T) {
	root := t.TempDir()
	v := installedCast(t, &Library{dir: root})
	cast := PackCast{Ref: v.Ref, LocalCastID: "same", DomainID: v.Availability.DomainID, OperationID: "op", CharacterID: "NEW"}
	s := testPackStore(t, root)
	if _, err := s.db.Exec(packCastSchema); err != nil {
		t.Fatal(err)
	}
	if err := s.prepareCast(root, cast, []byte(castOriginal)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER fail_marker BEFORE UPDATE OF published ON gameplay_cast_operations
		BEGIN SELECT RAISE(ABORT, 'marker failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	l := &Library{dir: root}
	checkPending := func() {
		t.Helper()
		if op, err := l.ReadPackCast(cast.DomainID, cast.OperationID); err != nil || op != nil {
			t.Fatal("read published an unresolved intent", op, err)
		}
	}
	checkPending()
	if shelf, err := l.Shelf(); err != nil || len(shelf) != 0 {
		t.Fatal("prepared stage visible", err)
	}
	override := filepath.Join(root, ".pack-cast-"+cast.CharacterID, "card.json")
	if err := os.WriteFile(override, []byte(`{"name":"not the selected card"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := l.ImportPackCast(v.Ref, "same", cast.DomainID, "op"); err != errPackStorage {
		t.Fatal("altered stage accepted", err)
	}
	if err := os.Remove(override); err != nil {
		t.Fatal(err)
	}
	pending := cast
	pending.HistoryPending = true
	if adopted, err := l.ImportPackCast(v.Ref, "same", cast.DomainID, "op"); err != nil || adopted != pending {
		t.Fatal("physical adoption hidden by marker failure", adopted, err)
	}
	checkPending()
	shelf, err := l.Shelf()
	if err != nil || len(shelf) != 1 || shelf[0].Card.ID != cast.CharacterID {
		t.Fatal("adopted card", shelf, err)
	}
	edited := shelf[0].Card
	edited.Name = "After rename"
	if err := l.UpdateCard(edited); err != nil {
		t.Fatal(err)
	}
	s = testPackStore(t, root)
	if _, err := s.db.Exec("DROP TRIGGER fail_marker"); err != nil {
		t.Fatal(err)
	}
	l = &Library{dir: root}
	if replay, err := l.ImportPackCast(v.Ref, "same", cast.DomainID, "op"); err != nil || replay != cast {
		t.Fatal("retry after rename", replay, err)
	}
	if current, err := l.Shelf(); err != nil || len(current) != 1 || current[0].Card.Name != edited.Name {
		t.Fatal("edited card replaced on retry", current, err)
	}
}
