package tavern

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
)

// Counterparts of packages/dsh_tavern/test/t17_state_projection_test.dart.
// The Go prompt entry point also applies engine_state.dart's public-root gate.
func projectionCodes(issues []any) []string {
	var out []string
	for _, entry := range issues {
		out = append(out, entry.(storyObject)["code"].(string))
	}
	return out
}

func TestStateProjectionPublic(t *testing.T) {
	def := storyJSON([]byte(`{"schema":{"description":"public root","properties":{
		"shown":{"type":"string","description":"public label"},
		"hidden":{"x-dsh-hidden":true,"description":"HIDDEN_METADATA","properties":{"n":{"type":"integer","description":"HIDDEN_CHILD"}}},
		"bag":{"items":{"properties":{"name":{"type":"string"},"secret":{"type":"string","x-dsh-hidden":true}}}},
		"slots":{"items":{"type":"string","x-dsh-hidden":true}},
		"items":{"items":{"type":"integer"}},"unknownItems":{"type":"array"}
	}}}`)).(storyObject)
	value := storyJSON([]byte(`{"shown":"ok","hidden":{"n":999},"unknown":"UNKNOWN_ROOT",
		"bag":[{"name":"a","secret":"HIDDEN_VALUE","unknown":"UNKNOWN_VALUE"},{"name":"b"}],
		"slots":["HIDDEN_SLOT_0","HIDDEN_SLOT_1"],"items":[1,"WRONG_TYPE",3],"unknownItems":["UNKNOWN_ITEM"]}`))
	summary, role, depth, issues := stateProjection(def, value, true)
	want := `{"bag":[{"name":"a"},{"name":"b"}],"items":[1,null,3],"shown":"ok","slots":[null,null],"unknownItems":[null]}` + "\n/: public root\n/shown: public label"
	if summary != want || role != "system" || depth != 1 || len(issues) != 0 {
		t.Fatal(summary, role, depth, issues)
	}
	if !strings.Contains(string(encoded(value)), "HIDDEN_VALUE") {
		t.Fatal("input document was modified")
	}
	def["summary"] = "{{state:/bag/0}}|{{state:/hidden/n}}|{{state:/items/1}}|{{state:/slots/0}}|{{state:/unknownItems/0}}"
	summary, _, _, issues = stateProjection(def, value, true)
	if summary != `{"name":"a"}||||` || !slices.Equal(projectionCodes(issues), []string{"summary_pointer", "summary_pointer", "summary_pointer", "summary_pointer"}) {
		t.Fatal(summary, issues)
	}
}

func TestStateProjectionDescriptionsAndPins(t *testing.T) {
	def := storyJSON([]byte(`{"schema":{"properties":{
		"a/b":{"items":{"properties":{"note":{"type":"string","description":"row note","x-dsh-pin":true}}}},
		"hidden":{"x-dsh-hidden":true,"properties":{"n":{"type":"integer","x-dsh-hidden":false,"description":"PRIVATE","x-dsh-pin":true}}},
		"optional":{"type":"string","description":"not set"}
	}},"pin":["/hidden/n","/a~1b/0/note","/a~1b/9/note","/a~1b/-/note","/a~1b/02/note","bad",null,"/bad~2"]}`)).(storyObject)
	value := storyJSON([]byte(`{"a/b":[{"note":"one"},{}],"hidden":{"n":1}}`))
	summary, _, _, issues := stateProjection(def, value, true)
	want := `{"a/b":[{"note":"one"},{}]}` + "\n/a~1b/0/note: row note\n/a~1b/1/note: row note\n/optional: not set"
	if summary != want || !slices.Equal(projectionCodes(issues), []string{"state_pin", "pointer", "pointer", "pointer_escape"}) {
		t.Fatal(summary, issues)
	}
	for i, path := range []string{"/pin/4", "", "", "/bad~2"} {
		if issues[i].(storyObject)["path"] != path {
			t.Fatal(issues)
		}
	}
	var c stateSchemaCompiler
	hidden, pins, _ := statePaths(c.compile(def["schema"], "/schema", 0), def, value, true)
	if !slices.Equal(hidden, []string{"/hidden", "/hidden/n"}) ||
		!slices.Equal(pins, []string{"/a~1b/0/note", "/a~1b/1/note", "/hidden/n", "/a~1b/9/note", "/a~1b/-/note"}) {
		t.Fatal(hidden, pins)
	}
}

func TestStateProjectionArrayNulls(t *testing.T) {
	def := storyJSON([]byte(`{"schema":{"items":{"type":["string","null"]}},
		"summary":"{{state}}|{{state:/0}}|{{state:/1}}|{{state:/2}}|{{state:/-}}"}`)).(storyObject)
	summary, _, _, issues := stateProjection(def, []any{nil, 14, "end"}, true)
	if summary != `[null,null,"end"]|null||end|` || !slices.Equal(projectionCodes(issues), []string{"summary_pointer", "summary_pointer"}) ||
		issues[0].(storyObject)["path"] != "/1" || issues[1].(storyObject)["path"] != "/-" {
		t.Fatal(summary, issues)
	}
}

func TestStateProjectionTemplate(t *testing.T) {
	def := storyJSON([]byte(`{"schema":{"properties":{
		"text":{"type":"string"},"secret":{"type":"string","x-dsh-hidden":true},"n":{"type":["integer","null"]},
		"a/b~":{"type":"number"}}},"summary":"X={{state:/text}}|S={{state:/secret}}|N={{state:/n}}|U={{state:/unknown}}|P={{state:/a~1b~0}}|J={{state}}",
		"depth":0,"role":"user"}`)).(storyObject)
	value := storyObject{"text": "{{state:/secret}} {{getvar::secret}} <&>", "secret": "DO_NOT_REVEAL", "n": nil, "a/b~": json.Number("1.0")}
	summary, role, depth, issues := stateProjection(def, value, true)
	want := `X={{state:/secret}} {{getvar::secret}} <&>|S=|N=null|U=|P=1.0|J={"a/b~":1.0,"n":null,"text":"{{state:/secret}} {{getvar::secret}} <&>"}`
	if summary != want || role != "user" || depth != 0 || !slices.Equal(projectionCodes(issues), []string{"summary_pointer", "summary_pointer"}) {
		t.Fatal(summary, role, depth, issues)
	}
	def = storyObject{"schema": storyObject{"type": "string"}, "summary": "{{state}}|{{state:}}|{{state:/bad~2}}|{{state:not-a-path}}", "depth": 10000, "role": "assistant"}
	summary, role, depth, issues = stateProjection(def, "root", true)
	if summary != `"root"|root||` || role != "assistant" || depth != 10000 || !slices.Equal(projectionCodes(issues), []string{"pointer_escape", "pointer"}) {
		t.Fatal(summary, role, depth, issues)
	}
}

func TestStateProjectionDiagnostics(t *testing.T) {
	def := storyJSON([]byte(`{"schema":{"properties":{
		"n":{"type":"integer","x-dsh-pin":true,"x-dsh-show":"bar"},
		"s":{"type":"string","x-dsh-show":"future-widget"}
	}},"pin":["/n","/s","/unknown"],"depth":-1,"role":"future","summary":false}`)).(storyObject)
	value := storyObject{"n": 1, "s": "a"}
	summary, role, depth, issues := stateProjection(def, value, true)
	if summary != `{"n":1,"s":"a"}` || depth != 1 || role != "system" ||
		!slices.Equal(projectionCodes(issues), []string{"schema_show", "state_pin", "summary_depth", "summary_role", "summary_template"}) {
		t.Fatal(summary, depth, role, issues)
	}
	var c stateSchemaCompiler
	_, pins, issues := statePaths(c.compile(def["schema"], "/schema", 0), def, value, true)
	if !slices.Equal(pins, []string{"/n", "/s"}) || len(issues) != 1 {
		t.Fatal(pins, issues)
	}
}

func TestStateProjectionAbsentRoot(t *testing.T) {
	for _, tc := range []struct {
		schema storyObject
		value  any
		exists bool
	}{
		{storyObject{"type": "string", "x-dsh-hidden": true}, "HIDDEN", true},
		{storyObject{"type": "object"}, "WRONG_TYPE", true},
		{storyObject{"type": "string"}, "MISSING", false},
		{storyObject{"type": "number"}, math.Inf(1), true},
	} {
		def := storyObject{"schema": tc.schema, "summary": "never inject {{state}} {{state:}}"}
		summary, _, _, issues := stateProjection(def, tc.value, tc.exists)
		if summary != "" || !slices.Equal(projectionCodes(issues), []string{"summary_pointer"}) {
			t.Fatal(summary, issues)
		}
	}
	def := storyObject{"schema": storyObject{"type": "null"}}
	if summary, _, _, _ := stateProjection(def, nil, true); summary != "null" {
		t.Fatal(summary)
	}
}

func TestStateProjectionBlockedSchema(t *testing.T) {
	def := storyJSON([]byte(`{"schema":{"type":"object","allOf":[],"properties":{"ok":{"type":"string"}}},
		"summary":"show {{state:/ok}}"}`)).(storyObject)
	summary, _, _, issues := stateProjection(def, storyObject{"ok": "blocked"}, true)
	if summary != "" || !slices.Equal(projectionCodes(issues), []string{"schema_unsupported"}) {
		t.Fatal(summary, issues)
	}
	// A blocked child does not disable the root. Dart keeps its typed value.
	def = storyJSON([]byte(`{"schema":{"properties":{"typed":{"type":"integer","allOf":[]},"untyped":{"allOf":[]}}}}`)).(storyObject)
	summary, _, _, issues = stateProjection(def, storyObject{"typed": 23, "untyped": 24}, true)
	if summary != `{"typed":23}` || !slices.Equal(projectionCodes(issues), []string{"schema_unsupported", "schema_unsupported"}) {
		t.Fatal(summary, issues)
	}
}

func TestStateProjectionExplicitPublicDerivation(t *testing.T) {
	def := storyJSON([]byte(`{"schema":{"properties":{
		"secret":{"type":"string","x-dsh-hidden":true},
		"intentional":{"type":"string","x-dsh-derive":{"var":"secret"}}
	}},"init":{"secret":"AUTHOR_PUBLISHED"}}`)).(storyObject)
	if summary, _, _, _ := stateProjection(def, def["init"], true); summary != "{}" {
		t.Fatal("projection ran a derivation", summary)
	}
	var c stateSchemaCompiler
	value, ok, issues := stateInitial(c.compile(def["schema"], "/schema", 0), def)
	if !ok || len(issues) > 0 {
		t.Fatal(issues)
	}
	if summary, _, _, _ := stateProjection(def, value, true); summary != `{"intentional":"AUTHOR_PUBLISHED"}` {
		t.Fatal(summary)
	}
}

func stateProjection(definition storyObject, value any, exists bool) (summary, role string, depth int, issues []any) {
	var root *stateSchema
	if raw, ok := definition["schema"]; ok {
		var compiler stateSchemaCompiler
		root = compiler.compile(raw, "/schema", 0)
		if compiler.limit != nil {
			issues = append(issues, compiler.limit)
			root = nil
		}
		issues = append(issues, compiler.issues...)
		if root != nil && !root.blocked {
			var session stateSession
			session.compileRules(definition)
			issues = append(issues, session.Issues...)
		}
	}
	summary, role, depth, extra := stateSummary(root, definition, value, exists)
	return summary, role, depth, append(issues, extra...)
}
