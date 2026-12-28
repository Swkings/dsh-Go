package tavern

import (
	"slices"
	"testing"
)

// A real event position with a bad target is different from a reference in
// unrelated metadata. The former blocks only its corresponding execution domain.
func TestPackCompositionEventTargets(t *testing.T) {
	raw := storyJSON([]byte(`{
		"state":{"rules":[{"when":true,"do":[{"type":"event","name":"bell","data":null}]}]},
		"director":{"eventRules":{"v":1,"rules":[
			{"id":"chime","name":"bell","when":true,"do":[{"type":"event","name":"bell","data":null}]},
			{"id":"bad","name":"denied","when":true,"do":[{"type":"script"}]}]}},
		"other":{"name":"bell"}
	}`))
	legacy := newPackDeclaration(storyObject{"dshgo": raw}, true)
	const state = "/state/rules/0/do/0/name"
	const handler = "/director/eventRules/rules/0/name"
	const action = "/director/eventRules/rules/0/do/0/name"
	event := func(ptr string, source any, id string) storyObject {
		return storyObject{"pointer": ptr, "kind": "event", "source": source, "localId": id}
	}
	valid := event(state, "self", "bell")
	for _, tc := range []struct {
		name, issue string
		refs        []any
		blocked     string
	}{
		{"targets", "", []any{valid, event(handler, "card", "bell"), event(action, "peer", "bell")}, ""},
		{"malformed", "unsupported_reference", []any{event(state, nil, "bell")}, "state"},
		{"ambiguous", "unsupported_reference", []any{valid, valid}, "state"},
		{"not a handler ID", "unresolved_reference", []any{event(handler, "card", "chime")}, "event"},
		{"invalid handler", "unresolved_reference", []any{event(action, "self", "denied")}, "event"},
		{"raw binding ID", "unresolved_reference", []any{event(state, "target", "bell")}, "state"},
		{"opaque", "unsupported_reference", []any{event("/other/name", "self", "bell")}, ""},
		{"wrong kind", "unsupported_reference", []any{storyObject{"pointer": handler, "source": "peer", "kind": "asset", "localId": "bell"}}, "event"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := newPackDeclaration(storyObject{"dshgo": raw, "references": tc.refs}, true)
			source.aliases = map[string]string{"peer": "target", "self": "missing", "card": "missing"}
			c := packComposition{stateReferencesEligible: true, eventReferencesEligible: true}
			r := composedPack{bindingID: "source"}
			c.resolveReferences(&r, legacy, map[string]packDeclaration{"source": source, "target": legacy})
			if c.stateReferencesEligible != (tc.blocked != "state") || c.eventReferencesEligible != (tc.blocked != "event") {
				t.Fatal("wrong reference eligibility", c)
			}
			if tc.issue != "" {
				if !slices.Equal(r.issues, []string{tc.issue}) {
					t.Fatal(r.issues)
				}
				if tc.blocked != "" && (len(r.references) == 0 || r.references[len(r.references)-1].resolved) {
					t.Fatal("unresolved target lost")
				}
			} else if len(r.issues) != 0 || len(r.references) != 3 || r.references[0].targetBindingID != "source" ||
				!r.references[1].card || r.references[2].targetBindingID != "target" {
				t.Fatal(r)
			}
		})
	}
}

func TestPackCompositionAssetPositions(t *testing.T) {
	raw := storyJSON([]byte(`{
		"theme":{"fonts":["portrait"]},
		"components":{"enabled":{"0":"custom"}},
		"cast":[{"sprites":null,"card":{"assets":[{"uri":"opaque"}]}}],
		"state":{"rules":[{"do":[{"type":"notice","name":"ignored"}]}]}
	}`)).(storyObject)
	for pointer, want := range map[string]string{
		"/cast/0/sprites": "asset", "/cast/0/card/assets/0/uri": "asset",
		"/cast/00/sprites": "", "/cast/0/card/assets/+0/uri": "", "/theme/fonts/0": "",
		"/components/enabled/0": "", "/state/rules/0/do/0/name": "", "/~2": "",
	} {
		path, _ := stateTokens(pointer)
		if got := packReferencePosition(raw, path); got != want {
			t.Fatal(pointer, got)
		}
	}
}

func TestPackCompositionTargetEligibility(t *testing.T) {
	source := newPackDeclaration(storyJSON([]byte(`{
		"dshgo":{"components":{"enabled":["panel"]},"theme":{"background":"badge"}},
		"references":[
			{"pointer":"/components/enabled/0","kind":"component","source":"peer","localId":"panel"},
			{"pointer":"/theme/background","kind":"asset","source":"peer","localId":"badge"}
		]}`)).(storyObject), true)
	source.aliases = map[string]string{"peer": "target"}
	for _, test := range []struct {
		raw, problem string
		asset        bool
	}{
		{`null`, "dshgo_source_shape", false},
		{`{"v":2}`, "dshgo_source_version", false},
		{`{"components":{"custom":[{"id":"panel"},{"id":"panel"}]}}`, "", true},
	} {
		target := newPackDeclaration(storyObject{
			"dshgo": storyJSON([]byte(test.raw)), "resources": []any{storyObject{"kind": "asset", "localId": "badge"}},
		}, false)
		r := composedPack{bindingID: "source"}
		var c packComposition
		c.resolveReferences(&r, packDeclaration{}, map[string]packDeclaration{"source": source, "target": target})
		if target.problem != test.problem || len(r.references) != 2 || r.references[0].resolved || r.references[1].resolved != test.asset {
			t.Fatal(test.raw, target.problem, r)
		}
	}
}
