package tavern

import (
	"maps"
	"reflect"
	"testing"
)

func TestPackBindingReferences(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	v := installedCast(t, l)
	domain := v.Availability.DomainID
	resource, err := l.ImportPackCast(v.Ref, "same", domain, "\uFEFFresource'")
	if err != nil {
		t.Fatal(err)
	}
	member, err := l.ImportPackMember(v.Ref, "same", domain, "member")
	if err != nil {
		t.Fatal(err)
	}
	next, err := l.ImportPack(t.Context(), libraryPack(t, "cast", "two", "cover"))
	if err != nil {
		t.Fatal(err)
	}
	s := testPackStore(t, l.dir)
	global := PackScope{Kind: "global"}
	scope := PackScope{Kind: "character", TargetID: member.CharacterID}
	initial := PackRevision{DomainID: domain}
	target, err := s.updateScope(global, initial, "target", []PackEdit{
		{Kind: "create", PackRef: &v.Ref, ClientKey: "disabled", Enabled: new(false)},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	targetID := target.CreatedBindings["disabled"]
	create := PackEdit{Kind: "create", PackRef: &v.Ref, ClientKey: "local",
		Aliases:     map[string]string{"\uFEFFcard": targetID, "friend": targetID},
		CastImports: map[string]PackCastRef{"same": {domain, resource.OperationID}}}
	start, err := s.updateScope(scope, initial, "bind", []PackEdit{create}, false)
	if err != nil {
		t.Fatal(err)
	}
	first := start.Snapshot.Bindings[0]
	if !maps.Equal(first.CastImports, create.CastImports) || !maps.Equal(first.Aliases, create.Aliases) ||
		len(start.Snapshot.Issues) != 0 {
		t.Fatal("lost create references")
	}
	set := []PackEdit{
		{Kind: "setAliases", BindingID: first.BindingID, Aliases: map[string]string{"Card": first.BindingID}},
		{Kind: "setCastImports", BindingID: first.BindingID, Imports: map[string]PackCastRef{"same": {domain, member.OperationID}}},
	}
	preview, err := s.updateScope(scope, start.Snapshot.Token, "set", set, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TEMP TRIGGER reject_references BEFORE INSERT ON gameplay_operations
		WHEN NEW.operation_id='set' BEGIN SELECT RAISE(ABORT, 'reject receipt'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.updateScope(scope, start.Snapshot.Token, "set", set, false); err != errPackStorage {
		t.Fatal("receipt failure", err)
	}
	if live, err := s.scope(scope); err != nil || !reflect.DeepEqual(live, start.Snapshot) {
		t.Fatal("preview or failed receipt persisted edits", err)
	}
	if _, err := s.db.Exec("DROP TRIGGER reject_references"); err != nil {
		t.Fatal(err)
	}
	saved, err := s.updateScope(scope, start.Snapshot.Token, "set", set, false)
	if err != nil || !reflect.DeepEqual(saved, preview) {
		t.Fatal("committed references differed from preview", err)
	}
	b := saved.Snapshot.Bindings[0]
	if !maps.Equal(b.Aliases, set[0].Aliases) || !maps.Equal(b.CastImports, set[1].Imports) ||
		b.BindingRevision != 2 || saved.Snapshot.Token.Revision != 2 || b.OnceEpoch != first.OnceEpoch ||
		!reflect.DeepEqual(b.SourceMap, first.SourceMap) || len(saved.ResourceChanges) != 0 {
		t.Fatal("references must replace maps without changing the source ledger")
	}
	upgrade := []PackEdit{{Kind: "selectVersion", BindingID: b.BindingID, PackVersion: next.Version.Ref.PackVersion}, set[1]}
	up, err := s.updateScope(scope, saved.Snapshot.Token, "upgrade", upgrade, false)
	if err != nil || len(up.Snapshot.Issues) != 1 {
		t.Fatal("old source must remain usable", err)
	}
	want := storyObject{
		"code": "cast_source_version_mismatch", "bindingId": b.BindingID, "localCastId": "same",
		"castImport":    storyObject{"domainId": domain, "operationId": member.OperationID},
		"sourcePackRef": storyJSON(encoded(v.Ref)), "selectedPackRef": storyJSON(encoded(next.Version.Ref)),
		"characterId": member.CharacterID,
	}
	if !reflect.DeepEqual(up.Snapshot.Issues[0], want) || !maps.Equal(up.Snapshot.Bindings[0].CastImports, b.CastImports) {
		t.Fatal("version change lost the original import or its diagnostic")
	}
	clear := []PackEdit{
		{Kind: "setAliases", BindingID: b.BindingID, Aliases: map[string]string{}},
		{Kind: "setCastImports", BindingID: b.BindingID, Imports: map[string]PackCastRef{}},
	}
	end, err := s.updateScope(scope, up.Snapshot.Token, "clear", clear, false)
	if err != nil || !end.Changed || len(end.Snapshot.Issues) != 0 || len(end.Snapshot.Bindings[0].Aliases) != 0 ||
		len(end.Snapshot.Bindings[0].CastImports) != 0 {
		t.Fatal("explicit clear", err)
	}
	if live, err := s.scope(scope); err != nil || !reflect.DeepEqual(live, end.Snapshot) {
		t.Fatal("cleared references were not persisted", err)
	}
	if replay, err := s.updateScope(scope, saved.Snapshot.Token, "upgrade", upgrade, false); err != nil || !reflect.DeepEqual(replay, up) {
		t.Fatal("historical cast receipt", err)
	}
	retract := []PackEdit{
		{Kind: "setAliases", BindingID: b.BindingID, Aliases: map[string]string{"self": "missing"}},
		{Kind: "setCastImports", BindingID: b.BindingID, Imports: map[string]PackCastRef{"absent": {domain, "missing"}}},
		clear[0], clear[1],
	}
	if noop, err := s.updateScope(scope, end.Snapshot.Token, "retract", retract, false); err != nil ||
		noop.Changed || !reflect.DeepEqual(noop.Snapshot, end.Snapshot) {
		t.Fatal("intermediate maps affected final validation", err)
	}
	for _, changed := range [][]PackEdit{{set[0], clear[1]}, {clear[0], set[1]}, {clear[0], {Kind: "setCastImports", BindingID: b.BindingID}}} {
		if _, err := s.updateScope(scope, up.Snapshot.Token, "clear", changed, false); err != errPackOperation {
			t.Fatal("different request replayed the same operation", err)
		}
	}
	if shelf, err := l.Shelf(); err != nil || len(shelf) != 2 {
		t.Fatal("reference changes must never import or remove cards", err)
	}
}

func TestPackBindingAliasTargetsAndLegacyReceipt(t *testing.T) {
	s := testPackStore(t, t.TempDir())
	v := installBindingPack(t, s, "one", `[]`)
	scope := PackScope{Kind: "global"}
	initial := PackRevision{DomainID: v.Availability.DomainID}
	base := PackEdit{Kind: "create", PackRef: &v.Ref, ClientKey: "one"}
	bad := base
	bad.Aliases = map[string]string{"friend": "unknown"}
	if _, err := s.updateScope(scope, initial, "first", []PackEdit{bad}, false); err != errPackBindingMissing {
		t.Fatal("missing alias target in an empty catalog", err)
	}
	start, err := s.updateScope(scope, initial, "first", []PackEdit{base}, false)
	if err != nil {
		t.Fatal(err)
	}
	var request []byte
	if s.db.QueryRow("SELECT request_json FROM gameplay_operations WHERE operation_id='first'").Scan(&request) != nil {
		t.Fatal("missing request")
	}
	row := storyJSON(request).(storyObject)["edits"].([]any)[0].(storyObject)
	if _, ok := row["castImports"]; ok || !reflect.DeepEqual(row["aliases"], storyObject{}) {
		t.Fatal("create receipt identity changed")
	}
	if _, err := s.db.Exec(`UPDATE gameplay_operations SET result_json=json_remove(result_json, '$.snapshot.bindings[0].castImports')`); err != nil {
		t.Fatal(err)
	}
	base.Aliases, base.CastImports = map[string]string{}, map[string]PackCastRef{}
	if replay, err := s.updateScope(scope, initial, "first", []PackEdit{base}, false); err != nil || !reflect.DeepEqual(replay, start) {
		t.Fatal("receipt predating cast imports", err)
	}
	id := start.CreatedBindings["one"]
	for _, invalid := range []PackEdit{
		{Kind: "setAliases", BindingID: id, Aliases: map[string]string{"": id}},
		{Kind: "setAliases", BindingID: id, Aliases: map[string]string{"card": id}},
		{Kind: "setAliases", BindingID: id, Aliases: map[string]string{"self": id}},
		{Kind: "setAliases", BindingID: id, Aliases: map[string]string{"friend": ""}},
		{Kind: "create", PackRef: &v.Ref, ClientKey: "two", Imports: map[string]PackCastRef{}},
		{Kind: "remove", BindingID: id, Aliases: map[string]string{}},
		{Kind: "setCastImports", BindingID: id, CastImports: map[string]PackCastRef{}},
	} {
		if _, err := s.updateScope(scope, start.Snapshot.Token, "invalid", []PackEdit{invalid}, false); err != errPackEdit {
			t.Fatal("invalid edit or alias", err)
		}
	}
	if _, err := s.updateScope(scope, start.Snapshot.Token, "unknown", []PackEdit{bad}, false); err != errPackBindingMissing {
		t.Fatal("unknown alias target", err)
	}
}

func TestPackBindingCastAuthority(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	v := installedCast(t, l)
	domain := v.Availability.DomainID
	cast, err := l.ImportPackCast(v.Ref, "same", domain, "adopt")
	if err != nil {
		t.Fatal(err)
	}
	other, err := l.ImportPack(t.Context(), libraryPack(t, "other", "one", "cover"))
	if err != nil {
		t.Fatal(err)
	}
	s := testPackStore(t, l.dir)
	scope := PackScope{Kind: "global"}
	initial := PackRevision{DomainID: domain}
	ref := PackCastRef{domain, cast.OperationID}
	for _, c := range []struct {
		pack PackRef
		id   string
		ref  PackCastRef
		want error
	}{
		{v.Ref, "", ref, errPackCastInvalid},
		{v.Ref, "same", PackCastRef{domain, ""}, errPackCastInvalid},
		{v.Ref, "same", PackCastRef{"", cast.OperationID}, errPackCastInvalid},
		{v.Ref, "same", PackCastRef{"foreign", cast.OperationID}, errPackCastMissing},
		{v.Ref, "same", PackCastRef{domain, "other"}, errPackCastMissing},
		{v.Ref, "Same", ref, errPackCastMismatch},
		{other.Version.Ref, "same", ref, errPackCastMismatch},
	} {
		create := PackEdit{Kind: "create", PackRef: &c.pack, ClientKey: "x", CastImports: map[string]PackCastRef{c.id: c.ref}}
		if _, err := s.updateScope(scope, initial, "create", []PackEdit{create}, false); err != c.want {
			t.Fatal("bad import reference", err, c.want)
		}
	}
	create := PackEdit{Kind: "create", PackRef: &v.Ref, ClientKey: "x", CastImports: map[string]PackCastRef{"same": ref}}
	saved, err := s.updateScope(scope, initial, "create", []PackEdit{create}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE gameplay_cast_operations SET published=0"); err != nil {
		t.Fatal(err)
	}
	id := saved.CreatedBindings["x"]
	set := PackEdit{Kind: "setCastImports", BindingID: id, Imports: create.CastImports}
	if _, err := s.updateScope(scope, saved.Snapshot.Token, "pending", []PackEdit{set}, true); err != errPackCastPending {
		t.Fatal("prepared import accepted in preview", err)
	}
	if replay, err := s.updateScope(scope, initial, "create", []PackEdit{create}, false); err != nil || !reflect.DeepEqual(replay, saved) {
		t.Fatal("recorded operation was revalidated", err)
	}
	disabled, err := s.updateScope(scope, saved.Snapshot.Token, "disable", []PackEdit{
		{Kind: "setEnabled", BindingID: id, Enabled: new(false)},
	}, false)
	if err != nil || len(disabled.Snapshot.Issues) != 1 || disabled.Snapshot.Issues[0]["code"] != "cast_import_not_adopted" ||
		disabled.Snapshot.Issues[0]["state"] != "prepared" || disabled.Snapshot.Bindings[0].Enabled {
		t.Fatal("pending import blocked an unrelated edit or was silently ignored", err)
	}
	set.Imports = map[string]PackCastRef{}
	if clean, err := s.updateScope(scope, disabled.Snapshot.Token, "clear", []PackEdit{set}, false); err != nil ||
		!clean.Changed || len(clean.Snapshot.Issues) != 0 {
		t.Fatal("could not remove a stale reference", err)
	}
}
