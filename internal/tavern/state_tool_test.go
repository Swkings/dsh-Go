package tavern

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Counterparts of packages/dsh_tavern/test/t17_state_projection_test.dart.
func stateBranches(tool storyObject) []any {
	fn := tool["function"].(storyObject)
	params := fn["parameters"].(storyObject)
	ops := params["properties"].(storyObject)["ops"].(storyObject)
	return ops["items"].(storyObject)["anyOf"].([]any)
}

func stateToolFields(tool storyObject, op, path string, guarded bool) storyObject {
	for _, raw := range stateBranches(tool) {
		props := raw.(storyObject)["properties"].(storyObject)
		if props["op"].(storyObject)["enum"].([]any)[0] != op || (props["from"] != nil) != guarded {
			continue
		}
		spec := props["path"].(storyObject)
		if pattern, ok := spec["pattern"].(string); ok {
			if regexp.MustCompile(pattern).MatchString(path) {
				return props
			}
		} else if spec["enum"].([]any)[0] == path {
			return props
		}
	}
	return nil
}

func TestStateToolClosedEnvelope(t *testing.T) {
	def := storyFixture(t, `{"schema":{"properties":{
		"bag":{"items":{"properties":{"count":{"type":"integer"},"name":{"type":"string"}}}},
		"optional":{"type":"string","title":"Title","description":"label"}
	}}}`)
	before := storyCopy(def)
	tool, issues := stateTool(def, storyObject{"bag": []any{}}, true, true)
	fn := tool["function"].(storyObject)
	if len(issues) != 0 || fn["name"] != "update_state" || fn["strict"] != true || !stateEqual(def, before) {
		t.Fatal(fn["name"], issues)
	}
	var check func(any)
	check = func(v any) {
		switch v := v.(type) {
		case storyObject:
			if v["type"] == "object" {
				props := v["properties"].(storyObject)
				keys, ok := stateNames(v["required"])
				if !ok || !stateDistinct(keys) || len(keys) != len(props) || v["additionalProperties"] != false {
					t.Fatal(v)
				}
				for _, key := range keys {
					if props[key] == nil {
						t.Fatal(v)
					}
				}
			}
			for _, child := range v {
				check(child)
			}
		case []any:
			for _, child := range v {
				check(child)
			}
		}
	}
	check(fn["parameters"])
	if stateToolFields(tool, "remove", "", false) != nil || stateToolFields(tool, "remove", "/optional", true)["value"] != nil {
		t.Fatal("remove exposed on root or given a value")
	}
	fields := stateToolFields(tool, "set", "/optional", true)
	for _, key := range []string{"path", "value", "from"} {
		if fields[key].(storyObject)["description"] != "Title\nlabel" {
			t.Fatal(fields)
		}
	}
	delete(fn, "strict")
	other, _ := stateTool(def, nil, false, false)
	if !stateEqual(tool, other) {
		t.Fatal("non-strict tool must differ only in function.strict")
	}
}

func TestStateToolGuardDeltaAndNullable(t *testing.T) {
	def := storyJSON([]byte(`{"schema":{"properties":{
		"n":{"type":"integer","minimum":0,"maximum":10,"enum":[0,10],"x-dsh-step":2},
		"nullable":{"type":["string","integer","null"],"enum":["ok",1.0,true,null]},
		"onlyNull":{"type":"null"},
		"text":{"type":"string","enum":["ok"],"maxLength":2}
	}}}`)).(storyObject)
	tool, issues := stateTool(def, storyObject{"n": -20, "text": "long"}, true, true)
	if !slices.Equal(projectionCodes(issues), []string{"strict_nullable", "strict_nullable"}) ||
		issues[0].(storyObject)["path"] != "/schema/properties/nullable" ||
		issues[1].(storyObject)["kind"] != "unsupported" {
		t.Fatal(issues)
	}
	for _, tc := range []struct{ op, path, value, from string }{
		{"add", "/n", `{"type":"number"}`, `{"type":"integer"}`},
		{"set", "/text", `{"enum":["ok"],"type":"string"}`, `{"type":"string"}`},
		{"set", "/nullable", `{"anyOf":[{"enum":["ok"],"type":"string"},{"enum":[1.0],"type":"integer"}]}`, `{"anyOf":[{"type":"string"},{"type":"integer"}]}`},
	} {
		props := stateToolFields(tool, tc.op, tc.path, true)
		if string(encoded(props["value"])) != tc.value || string(encoded(props["from"])) != tc.from {
			t.Fatal(tc, props)
		}
	}
	if stateToolFields(tool, "set", "/onlyNull", false) != nil {
		t.Fatal("null-only branch exposed")
	}
}

func TestStateToolArrayPatterns(t *testing.T) {
	def := storyFixture(t, `{"schema":{"properties":{"a/b~.":{"items":{"properties":{"n+":{"type":"integer"}}}}}}}`)
	var c stateSchemaCompiler
	plan := stateModelPlan(c.compile(def["schema"], "/schema", 0), nil, false)
	for _, tc := range []struct {
		op, path string
		allowed  bool
	}{
		{"push", "/a~1b~0.", true}, {"set", "/a~1b~0./123456/n+", true}, {"add", "/a~1b~0./0/n+", true},
		{"set", "/a~1b~0./01/n+", false}, {"set", "/a~1b~0./-", false}, {"move", "/a~1b~0./-", true},
		{"move", "/a~1b~0./-/n+", false}, {"set", "/a~1b~0X/1/n+", false}, {"set", "/a~1b~0./1/nn", false},
	} {
		if plan.allows(tc.op, tc.path) != tc.allowed || (stateToolFields(plan.tool, tc.op, tc.path, false) != nil) != tc.allowed {
			t.Fatal(tc)
		}
	}
	move := stateToolFields(plan.tool, "move", "/a~1b~0./2", false)
	source := regexp.MustCompile(move["value"].(storyObject)["pattern"].(string))
	if !source.MatchString("/a~1b/~0x") || source.MatchString("/bad~2") {
		t.Fatal(source)
	}
}

func TestStateToolProtectedContainers(t *testing.T) {
	def := storyFixture(t, `{"schema":{"properties":{
		"bag":{"items":{"properties":{"name":{"type":"string"}}}},
		"blocked":{"type":"integer","allOf":[]},
		"derived":{"type":"integer","x-dsh-derive":1},
		"hidden":{"x-dsh-hidden":true,"properties":{"secret":{"type":"string","description":"PRIVATE"}}},
		"locked":{"type":"string","x-dsh-by":["user"]},
		"open":{"type":"integer"}
	}}}`)
	value := storyFixture(t, `{"bag":[{"name":"a"},{"name":"b","unknown":"SAVED"}],"hidden":{"secret":"SECRET"}}`)
	var c stateSchemaCompiler
	root := c.compile(def["schema"], "/schema", 0)
	plan := stateModelPlan(root, value, true)
	wire := string(encoded(plan.tool))
	for _, text := range []string{"blocked", "derived", "hidden", "locked", "secret", "PRIVATE", "unknown", "SAVED", "SECRET"} {
		if strings.Contains(wire, text) {
			t.Fatal("leaked", text)
		}
	}
	for _, path := range []string{"", "/bag", "/bag/0", "/bag/1", "/hidden/secret", "/locked", "/derived", "/blocked"} {
		if plan.allows("set", path) || stateToolFields(plan.tool, "set", path, false) != nil {
			t.Fatal(path)
		}
	}
	if !plan.allows("add", "/open") || !plan.allows("set", "/bag/1/name") || plan.allows("push", "/bag") {
		t.Fatal("array item or sibling permission")
	}
	bag := root.props["bag"]
	if stateModelWhole(bag, value["bag"]) || stateModelValue(bag, value["bag"]) ||
		stateModelValue(bag, []any{storyObject{}}) || stateModelValue(bag, []any{storyObject{"name": nil}}) ||
		!stateModelValue(bag, []any{storyObject{"name": "ok"}}) {
		t.Fatal("runtime model value permission")
	}
}

func TestStateToolUnavailableAndLimits(t *testing.T) {
	for _, tc := range []struct {
		schema string
		codes  []string
	}{
		{`{"type":"null"}`, []string{"strict_nullable"}},
		{`{"type":"string","x-dsh-hidden":true}`, nil},
		{`{"type":"object","allOf":[]}`, []string{"schema_unsupported", "schema_unsupported"}},
		{`{"type":"array"}`, nil},
	} {
		if tool, issues := stateTool(storyObject{"schema": storyFixture(t, tc.schema)}, nil, false, true); tool != nil || !slices.Equal(projectionCodes(issues), tc.codes) {
			t.Fatal(tc, issues)
		}
	}
	props := storyObject{}
	for i := range 257 {
		props[fmt.Sprintf("n%d", i)] = storyObject{"type": "integer"}
	}
	def := storyObject{"schema": storyObject{"properties": props, "type": "string"}}
	tool, _ := stateTool(def, "a", true, true)
	if len(stateBranches(tool)) != 4 || stateToolFields(tool, "set", "/n0", false) != nil {
		t.Fatal("unreachable properties consumed the branch budget")
	}
	for _, tc := range []struct {
		schema storyObject
		limit  string
	}{
		{storyObject{"properties": props}, "2048 operation branches"},
		{storyObject{"type": "string", "enum": []any{strings.Repeat("字", 100*1024)}}, "256 KiB UTF-8"},
	} {
		var c stateSchemaCompiler
		plan := stateModelPlan(c.compile(tc.schema, "/schema", 0), nil, false)
		if plan.tool != nil || len(plan.caps) != 0 || !slices.Equal(projectionCodes(plan.issues), []string{"strict_limit"}) ||
			!strings.Contains(plan.issues[0].(storyObject)["message"].(string), tc.limit) {
			t.Fatal(tc.limit, plan.issues)
		}
	}
}

func TestStateToolStrictByteBoundary(t *testing.T) {
	// Dart serializes this enum twice. The strict form is exactly 256 KiB.
	value := strings.Repeat("x", 130391)
	schema := storyObject{"type": "string", "enum": []any{value}}
	def := storyObject{"schema": schema}
	tool, issues := stateTool(def, nil, false, true)
	if text, _ := directJSON(tool); len(text) != 256*1024 || len(issues) != 0 {
		t.Fatal(len(text), issues)
	}
	schema["enum"] = []any{value + "x"}
	if tool, issues = stateTool(def, nil, false, false); tool != nil || !slices.Equal(projectionCodes(issues), []string{"strict_limit"}) {
		t.Fatal("strict byte budget must apply before removing function.strict", issues)
	}
}

func stateTool(definition storyObject, value any, exists, strict bool) (tool storyObject, issues []any) {
	raw, ok := definition["schema"]
	if !ok {
		return nil, nil
	}
	var c stateSchemaCompiler
	root := c.compile(raw, "/schema", 0)
	if c.limit != nil {
		issues = append(issues, c.limit)
	}
	issues = append(issues, c.issues...)
	if root == nil || root.blocked {
		// Both StateDefinition and its unavailable model plan report these issues.
		return nil, append(issues, issues...)
	}
	var session stateSession
	session.compileRules(definition)
	issues = append(issues, session.Issues...)
	plan := stateModelPlan(root, value, exists)
	if plan.tool != nil && !strict {
		delete(plan.tool["function"].(storyObject), "strict")
	}
	return plan.tool, append(issues, plan.issues...)
}
