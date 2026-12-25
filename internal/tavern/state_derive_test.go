package tavern

import (
	"math"
	"testing"
)

func TestStateDeriveInitial(t *testing.T) {
	root := writeSchema(t, `{"type":"object","default":{"n":1},"properties":{
		"n":{"type":"integer","default":9},"nullable":{"type":["null","number"],"default":3},
		"absent":{"properties":{"x":{"default":"unused"}}},
		"made":{"default":{},"properties":{"x":{"default":4}}},
		"list":{"items":{"properties":{"n":{"default":8}}}}
	}}`)
	init := storyObject{"n": 2, "nullable": nil, "list": []any{storyObject{}}}
	value, exists, issues := stateInitial(root, storyObject{"init": init})
	if !exists || len(issues) > 0 || !stateEqual(value, storyObject{"n": 2, "nullable": nil, "made": storyObject{"x": 4}, "list": []any{storyObject{"n": 8}}}) {
		t.Fatal(value, issues)
	}
	if len(init) != 3 || len(init["list"].([]any)[0].(storyObject)) != 0 {
		t.Fatal("mutated init")
	}
	value, exists, issues = stateInitial(root, nil)
	if !exists || len(issues) > 0 || !stateEqual(value.(storyObject)["n"], 1) {
		t.Fatal(value, issues)
	}
	root = writeSchema(t, `{"type":"null"}`)
	if _, ok, issues := stateInitial(root, storyObject{"init": nil}); !ok || len(issues) > 0 {
		t.Fatal(issues)
	}
	_, _, issues = stateInitial(root, nil)
	checkWriteIssue(t, issues, "initial_missing")
	root = writeSchema(t, `{"properties":{"n":{"type":"integer","default":1.5}}}`)
	_, _, issues = stateInitial(root, nil)
	checkWriteIssue(t, issues, "value_type")
}

func TestStateDeriveDependencies(t *testing.T) {
	root := writeSchema(t, `{"properties":{
		"copy":{"type":"integer","x-dsh-derive":{"var":"made.0.d"}},
		"made":{"x-dsh-derive":{"var":"base"},"items":{"properties":{"d":{"type":"integer","x-dsh-derive":{"var":"seed"}}}}},
		"base":{"type":"array","default":[{}]},"seed":{"type":"integer","default":7},
		"count":{"type":"integer","x-dsh-derive":{"var":"made.length"}},
		"text":{"type":"string","default":"ab"},"char":{"type":"string","x-dsh-derive":{"var":"text.1"}}
	}}`)
	value, exists, issues := stateInitial(root, nil)
	if !exists || len(issues) > 0 {
		t.Fatal(issues)
	}
	v := value.(storyObject)
	if !stateEqual(v["copy"], 7) || !stateEqual(v["made"], []any{storyObject{"d": 7}}) || !stateEqual(v["count"], 1) || v["char"] != "b" {
		t.Fatal(v)
	}
	for _, tc := range []struct{ code, src string }{
		{"derive_cycle", `{"a":{"x-dsh-derive":{"var":"b"}},"b":{"x-dsh-derive":{"var":"a"}}}`},
		{"derive_dependency", `{"a":{"x-dsh-derive":{"if":[true,1,{"var":"missing"}]}}}`},
		{"derive_array_dependency", `{"a":{"x-dsh-derive":{"var":["list.1",0]}},"list":{"items":{},"default":[]}}`},
		{"permission", `{"a":{"x-dsh-derive":1,"x-dsh-by":["user"]}}`},
	} {
		root := writeSchema(t, `{"properties":`+tc.src+`}`)
		_, _, issues := stateInitial(root, nil)
		checkWriteIssue(t, issues, tc.code)
	}
}

func TestStateDeriveStepAndRollback(t *testing.T) {
	root := writeSchema(t, `{"properties":{
		"x":{"type":"number","default":10},
		"d":{"type":"number","x-dsh-step":3,"x-dsh-derive":{"*":[{"var":"x"},10]}}
	}}`)
	base, ok, issues := stateInitial(root, nil)
	if !ok || len(issues) > 0 || !stateEqual(base, storyObject{"x": 10, "d": 100}) {
		t.Fatal(base, issues)
	}
	r := stateWrite(root, base, true, base, "user", writeOp("set", "/x", 11))
	if len(r.Issues) > 0 || !stateEqual(r.Value, storyObject{"x": 11, "d": 103}) || !stateEqual(r.Direct, storyObject{"x": 11, "d": 100}) || len(r.Derived) != 1 || statePointer(r.Derived[0]) != "/d" || len(r.Clamps) != 1 {
		t.Fatal(r)
	}
	bad := stateWrite(root, r.Value, true, base, "user", writeOp("set", "/x", 1e308))
	checkWriteIssue(t, bad.Issues, "logic_result")
	if !stateEqual(bad.Value, r.Value) {
		t.Fatal("failed derivation changed state")
	}
	checkWriteIssue(t, stateWrite(root, base, true, base, "user", writeOp("set", "", storyObject{"d": 3})).Issues, "derived")
}

func TestStateDeriveSignedZero(t *testing.T) {
	root := writeSchema(t, `{"properties":{
		"a":{"type":"number","x-dsh-derive":{"-":[0]}},
		"b":{"type":"boolean","x-dsh-derive":{"<":[{"/":[1,{"var":"a"}]},0]}}
	}}`)
	value, ok, issues := stateInitial(root, storyObject{"init": storyObject{"a": 0, "b": false}})
	if !ok || len(issues) > 0 {
		t.Fatal(issues)
	}
	v := value.(storyObject)
	if v["b"] != true || !math.Signbit(v["a"].(float64)) || !stateEqual(v["a"], 0) {
		t.Fatal(v)
	}
}
