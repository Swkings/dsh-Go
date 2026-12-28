package tavern

import (
	"reflect"
	"testing"
)

func TestPackBindingBatch(t *testing.T) {
	s := testPackStore(t, t.TempDir())
	first := installBindingPack(t, s, "one",
		`[{"kind":"asset","localId":"item","path":"a"}]`, packCodecFile{"a", "old"})
	second := installBindingPack(t, s, "two",
		`[{"kind":"opaque","localId":"item","path":"a"}]`, packCodecFile{"a", "new"})
	scope := PackScope{Kind: "global"}
	token := PackRevision{DomainID: first.Availability.DomainID}
	update := func(op string, edits ...PackEdit) PackReceipt {
		t.Helper()
		r, err := s.updateScope(scope, token, op, edits, false)
		if err != nil {
			t.Fatal(op, err)
		}
		if replay, err := s.updateScope(scope, token, op, edits, false); err != nil || !reflect.DeepEqual(replay, r) {
			t.Fatal("receipt replay", op, replay, err)
		}
		token = r.Snapshot.Token
		return r
	}
	created := update("create",
		PackEdit{Kind: "create", ClientKey: "a", PackRef: &first.Ref},
		PackEdit{Kind: "create", ClientKey: "b", PackRef: &first.Ref})
	a, b := created.CreatedBindings["a"], created.CreatedBindings["b"]
	// A resource-only edit may touch a binding with existing references.
	if _, err := s.db.Exec(`UPDATE gameplay_bindings SET aliases_json=?, cast_imports_json=?
		WHERE binding_id=?`, string(encoded(map[string]string{"friend": b})),
		`{"crew":{"domainId":"original","operationId":"cast"}}`, a); err != nil {
		t.Fatal(err)
	}
	if _, err := s.updateScope(scope, token, "invalid", []PackEdit{{Kind: "reorder", BindingIDs: []string{a, a}}}, false); err != errPackEdit {
		t.Fatal("duplicate binding", err)
	}
	swap := PackEdit{Kind: "reorder", BindingIDs: []string{b, a}}
	switchTo := PackEdit{Kind: "selectVersion", BindingID: a, PackVersion: "two"}
	changed := update("change", swap, switchTo)
	updated := changed.Snapshot.Bindings[1]
	if updated.BindingID != a || updated.BindingRevision != 2 || updated.OnceEpoch != 1 ||
		changed.Snapshot.Bindings[0].BindingRevision != 2 || updated.PackRef != second.Ref ||
		len(updated.SourceMap) != 2 || updated.SourceMap[1].StableID == updated.SourceMap[0].StableID ||
		len(changed.ResourceChanges) != 2 || changed.ResourceChanges[0]["change"] != "added" ||
		changed.ResourceChanges[1]["change"] != "removed" {
		t.Fatal("binding reorder or source kind changed", changed)
	}
	removed := update("remove", PackEdit{Kind: "remove", BindingID: a})
	if !removed.Snapshot.Bindings[1].Removed || removed.Snapshot.Bindings[1].Enabled {
		t.Fatal("missing binding tombstone")
	}
	enable := PackEdit{Kind: "setEnabled", BindingID: a, Enabled: new(true)}
	disable := PackEdit{Kind: "setEnabled", BindingID: a, Enabled: new(false)}
	revived := update("revive", PackEdit{Kind: "selectVersion", BindingID: a, PackVersion: "one"},
		enable, PackEdit{Kind: "resetOnce", BindingID: a})
	restored := revived.Snapshot.Bindings[1]
	if restored.BindingRevision != 4 || restored.OnceEpoch != 2 || restored.Removed || !restored.Enabled ||
		!reflect.DeepEqual(restored.SourceMap, updated.SourceMap) || revived.ResourceChanges[0]["newIdentity"] != false ||
		restored.Aliases["friend"] != b || restored.CastImports["crew"] != (PackCastRef{"original", "cast"}) {
		t.Fatal("lost prior state", restored)
	}
	if same := update("same", swap, disable, enable); same.Changed || same.Snapshot.Token != revived.Snapshot.Token {
		t.Fatal("no change advanced revisions", same)
	}
	update("disable", disable)
	if _, err := s.remove(first.Ref, first.Availability, "withdraw"); err != nil {
		t.Fatal(err)
	}
	unavailable := update("retracted", enable, disable)
	issues := unavailable.Snapshot.Issues
	if unavailable.Changed || len(issues) != 3 || issues[0]["code"] != "version_unavailable" ||
		issues[1]["code"] != "version_unavailable" || issues[2]["code"] != "cast_import_not_found" {
		t.Fatal("retracted enable", unavailable)
	}
	if _, err := s.updateScope(scope, token, "enable", []PackEdit{enable}, false); err != errPackUnavailable {
		t.Fatal("unavailable version enabled", err)
	}
	// Dart emits the cast issue before this binding's availability on read,
	// and after it in the committed edit receipt.
	want := unavailable.Snapshot
	want.Issues = []storyObject{issues[0], issues[2], issues[1]}
	if after, err := s.scope(scope); err != nil || !reflect.DeepEqual(after, want) {
		t.Fatal("readback", after, err)
	}
}
