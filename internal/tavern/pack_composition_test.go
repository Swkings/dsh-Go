package tavern

import (
	"reflect"
	"slices"
	"testing"
)

// Corresponds to Dart gameplay_composition_test's cross-source references.
// The same installed version has independent identities in every scope.
func TestPackCompositionRoles(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	pack, err := l.ImportPack(t.Context(), packCodecZIP(t, packCodecFile{packRoot, "\uFEFF" + `{
		"formatVersion":1,"packId":"atlas","packVersion":"1",
		"resources":[{"kind":"asset","localId":"asset","path":"a"}],
		"dshgo":{
			"state":{"rules":[{"when":true,"do":[{"type":"event","name":"event","data":null}]}]},
			"director":{"eventRules":{"v":1,"rules":[{"id":"handler","name":"event","when":true,"do":[]}]}},
			"components":{"custom":[{"id":"panel"}],"enabled":["panel","host-panel"]},
			"theme":{"background":"asset","fonts":{"a~/b":"asset"}}
		},
		"references":[
			{"pointer":"/state/rules/0/do/0/name","kind":"event","source":"global","localId":"event"},
			{"pointer":"/components/enabled/0","kind":"component","source":"self","localId":"panel"},
			{"pointer":"/components/enabled/1","kind":"component","source":"card","localId":"host-panel"},
			{"pointer":"/theme/background","kind":"asset","source":"card","localId":"asset"},
			{"pointer":"/theme/fonts/a~0~1b","kind":"asset","source":"actor","localId":"asset"}
		]}`}, packCodecFile{"a", "opaque"}))
	if err != nil {
		t.Fatal(err)
	}
	scope := func(kind, target, id string) PackSnapshot {
		return PackSnapshot{Scope: PackScope{kind, target}, Bindings: []PackBinding{{
			BindingID: id, Enabled: true, PackRef: pack.Version.Ref, Aliases: map[string]string{"global": "g", "actor": "c"},
		}}}
	}
	scopes := []PackSnapshot{scope("chat", "room", "t"), scope("character", "host", "h"),
		scope("character", "muted", "m"), scope("character", "actor", "c"), scope("global", "", "g")}
	card := storyJSON([]byte(`{"components":{"custom":[{"id":"host-panel"}]},"assets":[{"localId":"asset"}]}`)).(storyObject)
	tx, err := testPackStore(t, l.dir).db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	result, err := composePacks(tx, "host", "actor", card, scopes, []string{"actor", "muted"})
	if err != nil || len(result.rows) != 5 || !result.stateReferencesEligible || !result.eventReferencesEligible {
		t.Fatal("failed to compose group", err)
	}
	for i, r := range result.rows {
		if r.bindingID != []string{"g", "c", "m", "h", "t"}[i] || !r.eligible || r.name != "atlas" ||
			r.definition != (i == 0 || i >= 3) || r.worldInfo != (i != 3) || r.regex != (i < 2 || i == 4) {
			t.Fatal("wrong scope role", i, r)
		}
		if !r.definition {
			if len(r.references) != 0 || len(r.issues) != 0 {
				t.Fatal("roster-only declarations became active")
			}
			continue
		}
		refs := r.references
		if len(refs) != 5 || !refs[0].resolved || refs[0].targetBindingID != "g" ||
			!refs[1].resolved || refs[1].targetBindingID != r.bindingID || !refs[2].card || !refs[2].resolved ||
			!refs[3].card || refs[3].resolved || !refs[4].resolved || refs[4].targetBindingID != "c" ||
			!slices.Equal(r.issues, []string{"unresolved_reference"}) {
			t.Fatal("cross-source resolution", r)
		}
	}
	scopes[4].Bindings[0].Aliases["global"] = "c"
	scopes[0].Bindings[0].Aliases["global"] = "foreign"
	result, err = composePacks(tx, "host", "actor", card, scopes, []string{"actor", "muted"})
	if err != nil || result.stateReferencesEligible || result.rows[0].references[0].resolved || result.rows[4].references[0].resolved {
		t.Fatal("accepted a roster handler or out-of-context target", err)
	}
}

func TestPackCompositionCast(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	v := installedCast(t, l)
	cast, err := l.ImportPackMember(v.Ref, "same", v.Availability.DomainID, "adopt")
	if err != nil {
		t.Fatal(err)
	}
	next, err := l.ImportPack(t.Context(), packCodecZIP(t, packCodecFile{packRoot,
		`{"formatVersion":1,"packId":"cast","packVersion":"two"}`}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.RemovePack(v.Ref, v.Availability, "withdraw"); err != nil {
		t.Fatal(err)
	}
	ref := PackCastRef{cast.DomainID, cast.OperationID}
	scope := PackSnapshot{Scope: PackScope{Kind: "global"}, Bindings: []PackBinding{
		{BindingID: "old", Enabled: true, PackRef: v.Ref},
		{BindingID: "inactive", Enabled: false, PackRef: next.Version.Ref},
		{BindingID: "removed", Enabled: true, Removed: true, PackRef: next.Version.Ref},
		{BindingID: "current", Enabled: true, PackRef: next.Version.Ref,
			CastImports: map[string]PackCastRef{"same": ref, "different": ref, "missing": {cast.DomainID, "absent"}}},
	}}
	tx, err := testPackStore(t, l.dir).db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	result, err := composePacks(tx, "host", "host", nil, []PackSnapshot{scope}, nil)
	if err != nil || len(result.rows) != 1 {
		t.Fatal("unexpected active bindings", err)
	}
	row := result.rows[0]
	if row.bindingID != "current" || !reflect.DeepEqual(row.cast, map[string]PackCast{"same": cast}) ||
		!slices.Equal(row.issues, []string{"cast_import_mismatch", "cast_import_not_found", "cast_source_version_mismatch"}) {
		t.Fatal("adopted receipt lost or unconfirmed mapping granted", row)
	}
}

func TestPackCompositionRequiresRealContext(t *testing.T) {
	a := PackSnapshot{Scope: PackScope{"character", "a"}, Bindings: []PackBinding{{BindingID: "same"}}}
	b := PackSnapshot{Scope: PackScope{"character", "b"}, Bindings: a.Bindings}
	for _, scopes := range [][]PackSnapshot{{a, a}, {a, b}, {{Scope: PackScope{"character", "outside"}}},
		{{Scope: PackScope{"chat", "x"}}, {Scope: PackScope{"chat", "y"}}}} {
		if _, err := compositionScopes("a", "b", scopes, []string{"b"}); err != errPackScope {
			t.Fatal("ambiguous or foreign scope accepted")
		}
	}
	if _, err := compositionScopes("a", "b", nil, nil); err != errPackScope {
		t.Fatal("foreign actor accepted")
	}
}
