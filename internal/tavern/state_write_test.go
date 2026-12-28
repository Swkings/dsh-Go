package tavern

import (
	"math"
	"slices"
	"testing"
)

func stateWrite(root *stateSchema, current any, exists bool, baseline any, actor string, operation any) stateCandidate {
	s := stateSession{root: root, baseline: baseline}
	s.Value, s.ValueExists = current, exists
	return s.write(actor, operation)
}

func writeSchema(t *testing.T, src string) *stateSchema {
	t.Helper()
	var c stateSchemaCompiler
	root := c.compile(storyJSON([]byte(src)), "/schema", 0)
	if root == nil || root.blocked {
		t.Fatal(c.issues, c.limit)
	}
	return root
}

func writeOp(op, path string, value any) storyObject {
	raw := storyObject{"op": op, "path": path, "why": "test"}
	if op != "remove" {
		raw["value"] = value
	}
	return raw
}

func checkWriteIssue(t *testing.T, issues []any, code string) {
	t.Helper()
	if len(issues) == 0 || issues[0].(storyObject)["code"] != code {
		t.Fatalf("want %s, got %v", code, issues)
	}
}

func TestStatePointerEdits(t *testing.T) {
	root := writeSchema(t, `{"properties":{
		"a/b":{"properties":{"~x":{"type":"integer"},"~1":{"type":"integer"}}},
		"01":{"type":"integer"},"":{"type":"integer"},
		"box":{"properties":{"x":{}}},"a":{"items":{"type":"integer"}}
	}}`)
	current := any(storyObject{"a/b": storyObject{}, "a": []any{1, 2}})
	for i, path := range []string{"/a~1b/~0x", "/a~1b/~01", "/01", "/"} {
		result := stateWrite(root, current, true, current, "user", writeOp("set", path, i))
		if len(result.Issues) > 0 {
			t.Fatal(result)
		}
		current = result.Value
	}
	if !stateEqual(current, storyObject{"a/b": storyObject{"~x": 0, "~1": 1}, "01": 2, "": 3, "a": []any{1, 2}}) {
		t.Fatal(current)
	}
	for path, code := range map[string]string{"a": "pointer", "/a~": "pointer_escape", "/a~2": "pointer_escape", "/box/x": "missing_parent", "/a/2": "array_index", "/a/01": "unknown_path", "/a/-": "array_index", "/other": "unknown_path"} {
		result := stateWrite(root, current, true, current, "user", writeOp("set", path, 9))
		checkWriteIssue(t, result.Issues, code)
	}
	move := writeOp("move", "/a/-", "/a/0")
	move["from"] = nil
	result := stateWrite(root, current, true, current, "user", move)
	if len(result.Issues) > 0 || !stateEqual(result.Value.(storyObject)["a"], []any{2, 1}) || result.Conflict.(storyObject)["actualExists"] != false {
		t.Fatal(result)
	}
	bad := stateWrite(root, current, true, current, "user", writeOp("move", "/box/x", "/a/0"))
	checkWriteIssue(t, bad.Issues, "missing_parent")
	if !stateEqual(current.(storyObject)["a"], []any{1, 2}) {
		t.Fatal("failed move lost source")
	}
}

func TestStateWriteRootAndArray(t *testing.T) {
	root := writeSchema(t, `{"type":["array","integer"],"items":{"type":"integer","maximum":3}}`)
	checkWriteIssue(t, stateWrite(root, nil, false, nil, "rules", writeOp("set", "/0", 1)).Issues, "value_missing")
	set := stateWrite(root, nil, false, nil, "user", writeOp("set", "", []any{1, 2}))
	pushed := stateWrite(root, set.Value, true, nil, "rules", writeOp("push", "", 100))
	if !stateEqual(pushed.Value, []any{1, 2, 3}) || !slices.Equal(pushed.Structural, []string{""}) || len(pushed.Clamps) != 1 {
		t.Fatal(pushed)
	}
	removed := stateWrite(root, pushed.Value, true, nil, "user", writeOp("remove", "/1", nil))
	if !stateEqual(removed.Value, []any{1, 3}) {
		t.Fatal(removed)
	}
	moved := stateWrite(root, removed.Value, true, nil, "user", writeOp("move", "", "/1"))
	if !stateEqual(moved.Value, 3) {
		t.Fatal(moved)
	}
	checkWriteIssue(t, stateWrite(root, moved.Value, true, nil, "user", writeOp("remove", "", nil)).Issues, "remove_root")
	for _, op := range []any{nil, storyObject{"op": "set", "path": "", "value": 1}, storyObject{"op": "remove", "path": "", "why": "", "value": nil}, writeOp("set", "", math.NaN())} {
		checkWriteIssue(t, stateWrite(root, nil, false, nil, "user", op).Issues, "operation_shape")
	}
}

func TestStateWritePermissionsAndPaths(t *testing.T) {
	root := writeSchema(t, `{"properties":{
		"secret":{"x-dsh-hidden":true,"x-dsh-by":["rules"],"properties":{"x":{"type":"integer","x-dsh-by":["user","rules"],"x-dsh-hidden":false}}},
		"public":{"type":"integer","x-dsh-pin":true},"blocked":{"pattern":"no","properties":{"y":{"type":"integer"}}},
		"list":{"items":{"x-dsh-hidden":true}},"private":{"x-dsh-hidden":"invalid"}
	}}`)
	value := storyObject{"secret": storyObject{"x": 1}, "public": 2, "blocked": storyObject{"y": 0}, "list": []any{1, 2}}
	for _, tc := range []struct {
		path, code string
		value      any
	}{
		{"/secret/x", "permission", 2}, {"", "permission", storyObject{"public": 3, "blocked": value["blocked"], "list": value["list"]}}, {"/blocked/y", "unsupported_subtree", 7},
	} {
		checkWriteIssue(t, stateWrite(root, value, true, value, "user", writeOp("set", tc.path, tc.value)).Issues, tc.code)
	}
	if result := stateWrite(root, value, true, value, "rules", writeOp("set", "/secret/x", 2)); len(result.Issues) > 0 {
		t.Fatal(result)
	}
	checkWriteIssue(t, stateWrite(root, value, true, value, "model", writeOp("set", "/list/0", 8)).Issues, "hidden")
	hidden, pins, issues := statePaths(root, storyObject{"pin": []any{"/public", "/secret/x", "/missing", "/bad~2"}}, value, true)
	if !slices.Equal(hidden, []string{"/list/0", "/list/1", "/private", "/secret", "/secret/x"}) || !slices.Equal(pins, []string{"/public", "/secret/x"}) || len(issues) != 2 {
		t.Fatal(hidden, pins, issues)
	}
}

func TestStateWriteSteps(t *testing.T) {
	root := writeSchema(t, `{"items":{"type":"integer","x-dsh-step":5}}`)
	a := []any{0, 100, 200}
	for _, tc := range []struct {
		op, path string
		value    any
		code     string
	}{
		{"remove", "/0", nil, "step_structural"}, {"move", "/2", "/0", "step_structural"}, {"push", "", 300, "step_baseline"},
	} {
		r := stateWrite(root, a, true, a, "user", writeOp(tc.op, tc.path, tc.value))
		checkWriteIssue(t, r.Issues, tc.code)
	}
	root = writeSchema(t, `{"type":"integer","minimum":9007199254740993,"x-dsh-step":1}`)
	const base = int64(9007199254740993)
	r := stateWrite(root, base, true, base, "rules", writeOp("add", "", 1))
	for _, n := range []int{1, 4} {
		r = stateWrite(root, r.Value, true, base, "user", writeOp("add", "", n))
		if r.Value != base+1 || len(r.Clamps) != 1 {
			t.Fatal(r)
		}
	}
}

func TestStateWriteNumberEdges(t *testing.T) {
	const maxInt = int64(math.MaxInt64)
	root := writeSchema(t, `{"type":"integer","exclusiveMaximum":9223372036854775808.0}`)
	r := stateWrite(root, maxInt, true, maxInt, "user", writeOp("add", "", 1))
	if len(r.Issues) > 0 || r.Value != maxInt || !stateEqual(r.Clamps, []any{storyObject{"requested": float64(1 << 63), "actual": maxInt, "path": ""}}) {
		t.Fatal(r)
	}
	checkWriteIssue(t, stateWrite(root, maxInt, true, maxInt, "user", writeOp("add", "", 2)).Issues, "numeric_precision")
	root = writeSchema(t, `{"type":"integer","minimum":0.2,"exclusiveMaximum":3,"enum":[1]}`)
	r = stateWrite(root, 1, true, 1, "user", writeOp("set", "", 8))
	checkWriteIssue(t, r.Issues, "value_enum")
	if !stateEqual(r.Clamps[0].(storyObject)["actual"], 2) || r.Value != 1 {
		t.Fatal(r)
	}
	checkWriteIssue(t, stateWrite(root, 1, true, 1, "user", writeOp("set", "", 1.5)).Issues, "value_type")
	root = writeSchema(t, `{"type":"number","exclusiveMaximum":3}`)
	checkWriteIssue(t, stateWrite(root, 1, true, 1, "user", writeOp("set", "", 8)).Issues, "value_exclusive_maximum")
}

func TestStateCapturedModelPermissions(t *testing.T) {
	def := storyFixture(t, `{"schema":{"type":"object","properties":{
	  "counts":{"type":"array","items":{"type":"integer"}},
	  "score":{"type":["integer","null"],"x-dsh-step":3},
	  "profile":{"type":"object","properties":{"name":{"type":"string"}}},
	  "hidden":{"type":"integer","x-dsh-hidden":true},
	  "note":{"type":"string","x-dsh-by":["user"]}}}}`)
	original := storyFixture(t, `{"counts":[1],"score":1,"profile":{"name":"old","unknown":5},"hidden":9,"note":"safe"}`)
	s := startStateSession(def, original, true, nil, false)
	invoke := func(op, path string, value any, code string) {
		t.Helper()
		accepted := s.apply([]any{writeOp(op, path, value)}, "model", "tool:0:request")
		if accepted != (code == "") {
			t.Fatal(op, path, s.Issues)
		}
		if !accepted && s.Issues[len(s.Issues)-1].(storyObject)["code"] != code {
			t.Fatal(op, path, code, s.Issues)
		}
	}
	invoke("set", "/score", 2, "model_capability")
	s.plan = stateModelPlan(s.root, s.baseline, s.baselineExists)
	invoke("set", "/hidden", 2, "hidden")
	invoke("set", "/note", "unsafe", "permission")
	invoke("set", "/score", nil, "model_value")
	invoke("push", "/counts", nil, "model_value")
	invoke("move", "/score", "/profile", "model_capability")
	invoke("set", "/profile", storyObject{"name": "new"}, "model_capability")
	invoke("set", "/profile/name", "new", "")
	invoke("push", "/counts", 2, "")
	invoke("add", "/counts/1", 2, "")
	invoke("add", "/score", 2, "")
	invoke("add", "/score", 2, "")
	got := s.finish(true)
	want := storyFixture(t, `{"counts":[1,4],"score":4,"profile":{"name":"new","unknown":5},"hidden":9,"note":"safe"}`)
	if !got.Applied || !stateEqual(got.Value, want) || !stateEqual(original["score"], 1) {
		t.Fatal(got)
	}
}
