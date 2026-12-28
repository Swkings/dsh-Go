package tavern

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPackMemberIdentity(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	v := installedCast(t, l)
	if !slices.Equal(v.Cast, []PackMember{{LocalID: "same", Name: "Manifest child"}}) {
		t.Fatal("missing cast display", v.Cast)
	}
	domain := v.Availability.DomainID
	resource, err := l.ImportPackCast(v.Ref, "same", domain, "resource")
	if err != nil {
		t.Fatal(err)
	}
	// A pre-manifest catalog must remain readable before the first write.
	db, err := openPackDB(l.dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("ALTER TABLE gameplay_cast_operations DROP COLUMN from_manifest")
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	if prior, err := l.ReadPackCast(domain, "resource"); err != nil || prior == nil || *prior != resource || prior.FromManifest {
		t.Fatal("lost prior recording", err)
	}
	if _, err := l.ImportPackMember(v.Ref, "same", domain, "resource"); !errors.Is(err, errPackOperation) {
		t.Fatal("two sources shared an operation", err)
	}
	if _, err := l.RemovePack(v.Ref, v.Availability, "withdraw"); err != nil {
		t.Fatal(err)
	}
	actor, err := l.ImportPackMember(v.Ref, "same", domain, "member")
	if err != nil || !actor.FromManifest || actor.CharacterID == resource.CharacterID {
		t.Fatal("missing independent card", err)
	}
	if _, err := l.ImportPackCast(v.Ref, "same", domain, "member"); !errors.Is(err, errPackOperation) {
		t.Fatal("member operation replayed as resource", err)
	}
	restarted := &Library{dir: l.dir}
	for _, c := range []PackCast{actor, resource} {
		got, err := restarted.ReadPackCast(domain, c.OperationID)
		if err != nil || got == nil || *got != c {
			t.Fatal("receipt lost source", err)
		}
	}
	if _, err := restarted.ImportPackMember(v.Ref, "same", domain, "member"); err != nil {
		t.Fatal(err)
	}
	if all, err := restarted.Shelf(); err != nil || len(all) != 2 {
		t.Fatal("unexpected number of cards", err)
	}
	data, err := os.ReadFile(filepath.Join(l.dir, actor.CharacterID, "card"))
	if err != nil || !stateEqual(storyJSON(data), storyJSON([]byte(`{"spec":"chara_card_v3","spec_version":"3.0","data":{"name":"Manifest child"}}`))) {
		t.Fatal("not an independent CCv3 document", err)
	}
}

func TestPackMemberValidation(t *testing.T) {
	member := storyObject{"id": "c", "name": "fallback", "card": storyObject{"name": "One", "foreign": "private"}}
	manifest := storyObject{"dshgo": storyObject{"cast": []any{member, storyObject{"id": "d", "name": "Two"}, storyObject{"id": "e"}}}}
	v := PackVersion{Manifest: manifest}
	v.describe()
	if !slices.Equal(v.Cast, []PackMember{{"c", "One"}, {"d", "Two"}, {"e", "e"}}) || bytes.Contains(encoded(v), []byte("private")) {
		t.Fatal("unsafe projection")
	}
	data, err := packMemberCard(manifest, "c")
	if err != nil || !bytes.Contains(data, []byte("private")) || bytes.Contains(data, []byte("fallback")) {
		t.Fatal("lost nested data or included member fields", err)
	}
	if _, err := packMemberCard(manifest, "missing"); !errors.Is(err, errPackMissing) {
		t.Fatal(err)
	}
	for _, invalid := range []any{nil, 42, storyObject{"id": ""}, member} {
		manifest["dshgo"] = storyObject{"cast": []any{member, invalid}}
		if _, err := packMemberCard(manifest, "c"); !errors.Is(err, errPackInvalid) {
			t.Fatal("invalid or ambiguous cast", err)
		}
	}
}
