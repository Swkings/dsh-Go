package tavern

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

func storyFixture(t *testing.T, source string) storyObject {
	t.Helper()
	var obj storyObject
	if err := json.Unmarshal([]byte(source), &obj); err != nil {
		t.Fatal(err)
	}
	return obj
}

func storyHasIssue(result storyObject, code string) bool {
	for _, issue := range result["issues"].([]any) {
		if issue.(storyObject)["code"] == code {
			return true
		}
	}
	return false
}

// Native StoryDefinition.parse / StoryResult.toJson fixture. The annotation's
// supplementary key sorts before the private-use BMP key in Dart.
func TestStoryRulesNativeProgress(t *testing.T) {
	raw := storyFixture(t, `{"acts":[{"id":"a","title":"🗺️<A>&","goal":"向前","when":true,"minTurns":2},{"id":"b","maxTurns":0}],"tension":[-3,12.5],"endings":[{"id":"good","title":"天晴","when":{"var":"done"}}],"x~/":{"🗺":2.0,"\ue000":"\u2028"}}`)
	d := parseStory(raw, float64(1))
	if d.fingerprint != "31846df2d263c2aff0130944fc2f0c70359febe46a8edadaf676edc26dd0fbe3" {
		t.Fatal("native fingerprint mismatch", d.fingerprint)
	}
	raw["endings"].([]any)[0].(storyObject)["when"].(storyObject)["var"] = "mutated"
	preview := d.inspect(nil, false)
	act := preview["currentAct"].(storyObject)
	if preview["initialized"] != false || preview["valid"] != true || preview["currentActId"] != "a" || preview["actTurns"] != int64(0) ||
		act["goal"] != "向前" || act["tension"] != float64(-3) || act["maxTurns"] != nil || len(preview["unlockedEndings"].([]any)) != 0 {
		t.Fatal(preview)
	}
	issue := preview["issues"].([]any)[0].(storyObject)
	if issue["kind"] != "unknown" || issue["path"] != "/x~0~1" {
		t.Fatal(issue)
	}
	issue["kind"] = "invalid"
	first := d.settle(nil, false, storyObject{}, "first")
	if first["initialized"] != true || first["changed"] != true || first["valid"] != true || len(first["effects"].([]any)) != 0 || len(first["changes"].([]any)) != 7 {
		t.Fatal(first)
	}
	restored := storyFixture(t, string(encoded(first["runtime"])))
	restored["custom"] = storyObject{"future": []any{"unchanged"}}
	duplicate := d.settle(restored, true, storyObject{"done": true}, "first")
	if duplicate["changed"] != false || !reflect.DeepEqual(restored, duplicate["runtime"]) {
		t.Fatal("duplicate changed state")
	}
	second := d.settle(restored, true, storyObject{"done": true}, "second")
	want := storyFixture(t, `{"changes":[{"path":"/actId","oldExists":true,"newExists":true,"old":"a","new":"b"},{"path":"/actTurns","oldExists":true,"newExists":true,"old":1,"new":0},{"path":"/unlockedEndings","oldExists":true,"newExists":true,"old":[],"new":["good"]},{"path":"/lastInvocationId","oldExists":true,"newExists":true,"old":"first","new":"second"}],"effects":[{"type":"advance","source":"story","fromActId":"a","toActId":"b","completed":false,"reason":"condition","effectId":"second:story:0"},{"type":"unlock","kind":"ending","source":"story","id":"good","title":"天晴","effectId":"second:story:1"}]}`)
	for key, value := range want {
		if string(encoded(second[key])) != string(encoded(value)) {
			t.Fatalf("wrong %s: %s", key, encoded(second[key]))
		}
	}
	next := second["runtime"].(storyObject)
	next["custom"].(storyObject)["future"].([]any)[0] = "new"
	second["snapshot"].(storyObject)["unlockedEndings"].([]any)[0] = "changed"
	if restored["custom"].(storyObject)["future"].([]any)[0] != "unchanged" || next["unlockedEndings"].([]any)[0] != "good" {
		t.Fatal("input and result aliased")
	}
	branch := d.settle(restored, true, storyObject{}, "branch")
	if len(branch["effects"].([]any)) != 1 || len(branch["runtime"].(storyObject)["unlockedEndings"].([]any)) != 0 {
		t.Fatal("sibling inherited unlock")
	}
	third := d.settle(next, true, storyObject{"done": true}, "third")
	effects := third["effects"].([]any)
	if len(effects) != 1 || effects[0].(storyObject)["reason"] != "maximum" || effects[0].(storyObject)["toActId"] != nil {
		t.Fatal(third)
	}
	fourth := d.settle(third["runtime"], true, storyObject{"done": true}, "fourth")
	end := fourth["snapshot"].(storyObject)
	if end["completed"] != true || end["currentActId"] != "b" || end["actTurns"] != int64(1) || len(fourth["effects"].([]any)) != 0 {
		t.Fatal(fourth)
	}
}

func TestStoryRulesDefinitionValidation(t *testing.T) {
	if parseStory(nil, 1) != nil {
		t.Fatal("absent story created a definition")
	}
	for _, version := range []any{nil, "1", 2} {
		if !storyHasIssue(parseStory(storyObject{}, version).inspect(nil, false), "story_version") {
			t.Fatal("accepted unsupported version")
		}
	}
	for _, tt := range []struct{ source, code string }{
		{`{"acts":null}`, "story_acts"}, {`{"acts":[1]}`, "story_act"}, {`{"acts":[{"id":"a"},{"id":"a"}]}`, "story_act_id"},
		{`{"acts":[{"id":"a","goal":false}]}`, "story_act_text"}, {`{"acts":[{"id":"a","minTurns":1.5}]}`, "story_act_turns"},
		{`{"acts":[{"id":"a","minTurns":3,"maxTurns":2}]}`, "story_act_turns"}, {`{"acts":[{"id":"a","maxTurns":null}]}`, "story_act_turns"},
		{`{"endings":false}`, "story_endings"}, {`{"endings":[null]}`, "story_ending"},
		{`{"endings":[{"id":"e","title":"?"}]}`, "story_ending_when"}, {`{"endings":[{"id":"","title":"?","when":true}]}`, "story_ending_id"},
		{`{"endings":[{"id":"e","title":" ","when":true}]}`, "story_ending_title"}, {`{"outline":null}`, "story_outline"},
		{`{"tension":[1]}`, "story_tension"}, {`{"acts":[{"id":"a","when":{"if":[false,{"hostCode":"run"},true]}}]}`, "story_condition"},
	} {
		d := parseStory(storyFixture(t, tt.source), 1)
		result := d.settle(nil, false, nil, "x")
		if result["valid"] != false || result["runtimeExists"] != false || !storyHasIssue(result, tt.code) {
			t.Errorf("missing %s: %v", tt.code, result)
		}
	}
	for _, value := range []any{false, []any{}, storyObject{"x": math.Inf(1)}} {
		if !storyHasIssue(parseStory(value, 1).inspect(nil, false), "story_shape") {
			t.Fatal("accepted non-object or non-finite value")
		}
	}
}

func TestStoryRulesDefinitionLimits(t *testing.T) {
	size := 1024*1024 - len(`{"outline":""}`)
	text := strings.Repeat("界", size/3) + strings.Repeat("<", size%3)
	if parseStory(storyObject{"outline": text}, 1).inspect(nil, false)["executable"] != true ||
		!storyHasIssue(parseStory(storyObject{"outline": text + "x"}, 1).inspect(nil, false), "story_definition_limit") {
		t.Fatal("wrong encoded byte bound")
	}
	for _, key := range []string{"acts", "endings"} {
		entries := make([]any, 256)
		for i := range entries {
			entries[i] = storyObject{"id": fmt.Sprint(i), "title": "title", "when": false}
		}
		if parseStory(storyObject{key: entries}, 1).inspect(nil, false)["executable"] != true {
			t.Fatalf("rejected 256 %s", key)
		}
		if !storyHasIssue(parseStory(storyObject{key: append(entries, nil)}, 1).inspect(nil, false), "story_declaration_limit") {
			t.Fatal("missing declaration bound")
		}
	}
}

func TestStoryRulesConditionRollback(t *testing.T) {
	d := parseStory(storyFixture(t, `{"acts":[{"id":"a","when":true},{"id":"b"}],"endings":[{"id":"first","title":"1","when":true},{"id":"bad","title":"2","when":{"/":[1,{"var":"denominator"}]}}]}`), 1)
	if d.inspect(nil, false)["valid"] != true {
		t.Fatal("condition executed before settlement")
	}
	failed := d.settle(nil, false, storyObject{"denominator": 0}, "bad")
	issue := failed["issues"].([]any)[0].(storyObject)
	if failed["valid"] != false || failed["runtimeExists"] != false || failed["changed"] != false || len(failed["effects"].([]any)) != 0 ||
		issue["path"] != "/endings/1/when" || issue["code"] != "story_condition" || issue["cause"] == nil {
		t.Fatal(failed)
	}
	recovered := d.settle(nil, false, storyObject{"denominator": 1}, "ok")
	if len(recovered["effects"].([]any)) != 3 {
		t.Fatal(recovered)
	}
	d = parseStory(storyFixture(t, `{"acts":[{"id":"a","minTurns":2,"when":{"/":[1,0]}}]}`), 1)
	first := d.settle(nil, false, nil, "first")
	failed = d.settle(first["runtime"], true, nil, "second")
	if first["valid"] != true || failed["valid"] != false || !reflect.DeepEqual(first["runtime"], failed["runtime"]) {
		t.Fatal("minimum or rollback")
	}
	d = parseStory(storyFixture(t, `{"acts":[{"id":"a","maxTurns":0,"when":{"/":[1,0]}},{"id":"b","maxTurns":0}]}`), 1)
	forced := d.settle(nil, false, nil, "forced")
	if forced["valid"] != true || forced["runtime"].(storyObject)["actId"] != "b" || len(forced["effects"].([]any)) != 1 {
		t.Fatal("evaluated forced condition or skipped act")
	}
}

func TestStoryRulesReadOnlyProgress(t *testing.T) {
	d := parseStory(storyFixture(t, `{"acts":[{"id":"a"},{"id":"b"}],"endings":[{"id":"e","title":"E","when":false}]}`), 1)
	base := d.settle(nil, false, nil, "initial")["runtime"].(storyObject)
	for _, tt := range []struct {
		field string
		value any
		code  string
	}{
		{"version", 2, "story_runtime_version"}, {"definitionFingerprint", "changed", "story_runtime_definition"},
		{"actId", "unknown", "story_runtime_act"}, {"actTurns", -1, "story_runtime_turns"}, {"actTurns", int64(math.MaxInt64), "story_turn_overflow"},
		{"completed", true, "story_runtime_act"}, {"completed", nil, "story_runtime_completed"}, {"unlockedEndings", []any{"e", "e"}, "story_runtime_endings"},
		{"unlockedEndings", []any{"other"}, "story_runtime_endings"}, {"lastInvocationId", "", "story_runtime_invocation"},
		{"unknown", math.Inf(1), "story_runtime_shape"},
	} {
		raw := storyCopy(base).(storyObject)
		raw[tt.field] = tt.value
		result := d.settle(raw, true, nil, "next")
		if result["changed"] != false || !storyHasIssue(result, tt.code) || !reflect.DeepEqual(raw, result["runtime"]) {
			t.Errorf("accepted %s", tt.field)
		}
	}
	if !storyHasIssue(d.settle(nil, true, nil, "x"), "story_runtime_shape") || !storyHasIssue(d.settle(nil, false, nil, " "), "story_invocation") ||
		!storyHasIssue(d.settle(nil, false, math.Inf(1), "x"), "story_state") {
		t.Fatal("invalid runtime or invocation unexpectedly accepted")
	}
	newStory := parseStory(storyObject{"outline": "edited"}, 1)
	if !storyHasIssue(newStory.settle(base, true, nil, "x"), "story_runtime_definition") {
		t.Fatal("different fingerprint reinterpreted saved state")
	}
}

func TestStoryRulesEndingOnly(t *testing.T) {
	d := parseStory(storyFixture(t, `{"endings":[{"id":"e","title":"{{literal}}","when":{"var":"ready"}}]}`), 1)
	before := d.inspect(nil, false)
	if before["currentAct"] != nil || before["completed"] != true || before["actTurns"] != int64(0) {
		t.Fatal(before)
	}
	for _, value := range []any{nil, false, "", 0, []any{}, 1, "false", []any{false}, storyObject{}} {
		result := d.settle(nil, false, storyObject{"ready": value}, "x")
		effects := result["effects"].([]any)
		want := value == 1 || value == "false" || reflect.DeepEqual(value, []any{false}) || reflect.DeepEqual(value, storyObject{})
		if result["valid"] != true || (len(effects) == 1) != want || want && effects[0].(storyObject)["title"] != "{{literal}}" {
			t.Fatalf("unexpected ending for %v: %v", value, result)
		}
	}
}
