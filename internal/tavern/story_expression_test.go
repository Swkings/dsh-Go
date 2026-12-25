package tavern

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
)

// Use the pinned V8 cases directly so the two implementations share the
// same evaluation oracle without introducing another copy of the fixture.
func TestStoryExpressionOracle(t *testing.T) {
	raw, err := os.ReadFile("../../packages/dsh_tavern/test/t17_state_json_logic_test.dart")
	if err != nil {
		t.Fatal(err)
	}
	_, fixture, _ := strings.Cut(string(raw), "const _oracle = r'''")
	fixture, _, _ = strings.Cut(fixture, "'''")
	var oracle struct {
		Cases []struct {
			Name, ResultKind   string
			Rule, Data, Result any
		}
	}
	if err = json.Unmarshal([]byte(fixture), &oracle); err != nil || len(oracle.Cases) == 0 {
		t.Fatal("missing JsonLogic oracle", err)
	}
	for _, row := range oracle.Cases {
		t.Run(row.Name, func(t *testing.T) {
			got, issues := evaluateStoryExpression(row.Rule, row.Data)
			if row.ResultKind != "json" {
				if got != nil || len(issues) != 1 || issues[0]["code"] != "logic_result" {
					t.Fatal(got, issues)
				}
			} else if len(issues) != 0 || !reflect.DeepEqual(got, row.Result) {
				t.Fatal("value", got, "want", row.Result, "issues", issues)
			}
		})
	}
}

func TestStoryExpressionCompileAndShortCircuit(t *testing.T) {
	type expr = map[string]any
	bad := expr{"*": []any{}}
	wide := make([]any, 4096)
	var deep any = true
	for range 64 {
		deep = expr{"!": deep}
	}
	if len(compileStoryExpression(deep)) != 0 || len(compileStoryExpression(wide[:4095])) != 0 {
		t.Fatal("inclusive limits")
	}
	for _, tc := range []struct {
		expr, data    any
		code, message string
	}{
		{expr{"if": []any{true, 1, expr{"log": 0}}}, math.NaN(), "logic_operator", "Unsupported JsonLogic operator: log."},
		{expr{"and": []any{false, expr{"var": expr{"if": []any{true, "x", "y"}}}}}, nil, "logic_dynamic_var", "var requires a static string or finite numeric path."},
		{expr{"var": []any{}}, nil, "logic_dynamic_var", "var requires a static string or finite numeric path."},
		{expr{"or": []any{true, math.Inf(1)}}, nil, "logic_json", "Expression must be finite JSON."},
		{bad, math.NaN(), "logic_data", "Data must be finite JSON."},
		{expr{"var": []any{"", bad}}, nil, "logic_arity", "* requires an argument."},
		{expr{"!": deep}, nil, "logic_limit", "Expression exceeds 4096 nodes or depth 64."},
		{wide, nil, "logic_limit", "Expression exceeds 4096 nodes or depth 64."},
		{expr{"and": []any{}}, nil, "logic_result", "JsonLogic returned undefined, a non-JSON value or a non-finite number."},
	} {
		v, issues := evaluateStoryExpression(tc.expr, tc.data)
		want := []map[string]any{{"path": "", "kind": "invalid", "code": tc.code, "message": tc.message}}
		if v != nil || !reflect.DeepEqual(issues, want) {
			t.Fatal(v, issues, want)
		}
	}
	if len(compileStoryExpression(bad)) != 0 {
		t.Fatal("compile executed an operator")
	}
	for _, x := range []expr{
		{"if": []any{false, bad, true, 7, bad}},
		{"or": []any{7, bad}},
		{"and": []any{true, 7}},
	} {
		if v, issues := evaluateStoryExpression(x, nil); v != 7 || len(issues) != 0 {
			t.Fatal(v, issues)
		}
	}
}

func TestStoryExpressionCoercions(t *testing.T) {
	type expr = map[string]any
	const big = int64(1000000000000000128)
	data := expr{"1000000000000000100": "found", "x": "甲🐋", "items": []any{1, 2}}
	for _, tc := range []struct {
		expr expr
		want any
	}{
		{expr{"var": big}, "found"},
		{expr{"var": "x.length"}, 3},
		{expr{"var": "x.0"}, "甲"},
		{expr{"<": []any{expr{"var": "x.1"}, expr{"var": "x.2"}}}, true},
		{expr{"===": []any{expr{"var": "x.1"}, expr{"var": "x.2"}}}, false},
		{expr{"var": "items.length"}, 2},
		{expr{"var": []any{"items.01", "missing"}}, "missing"},
		{expr{"==": []any{[]any{}, false}}, true},
		{expr{"===": []any{[]any{}, []any{}}}, false},
		{expr{"<": []any{"20", "3"}}, true},
		{expr{"<": []any{"🐋", "\ue000"}}, true},
		{expr{"===": []any{int64(9007199254740993), float64(9007199254740992)}}, true},
		{expr{"==": []any{[]any{big, 1e-6, 1e-7, 1e20, 1e21}, "1000000000000000100,0.000001,1e-7,100000000000000000000,1e+21"}}, true},
		{expr{"-": []any{"0X10", "0b10"}}, 14.0},
		{expr{"-": []any{"0o10", false}}, 8.0},
		{expr{"-": []any{"0x10000000000000000", 0}}, float64(1 << 64)},
		{expr{"*": []any{"2x"}}, "2x"},
		{expr{">": []any{expr{"/": []any{1, 0}}, 1}}, true},
		{expr{"%": []any{-7, expr{"/": []any{1, 0}}}}, -7.0},
	} {
		got, issues := evaluateStoryExpression(tc.expr, data)
		if !reflect.DeepEqual(got, tc.want) || len(issues) != 0 {
			t.Fatal(tc.expr, got, issues, tc.want)
		}
	}
	if v, issues := evaluateStoryExpression(expr{"var": "x.1"}, data); len(issues) != 0 || string(encoded(v)) != `"\ud83d"` {
		t.Fatal(v, issues)
	}
	for _, text := range []string{"0x-1", "0x+1", "0b-1", "0o+7", "\u00851", "1_000"} {
		if _, issues := evaluateStoryExpression(expr{"-": []any{text, 0}}, nil); len(issues) != 1 || issues[0]["code"] != "logic_result" {
			t.Fatal(text, issues)
		}
	}
}

func TestStoryExpressionMinMax(t *testing.T) {
	type expr = map[string]any
	for _, op := range []string{"min", "max"} {
		bad := expr{op: []any{"not a number", expr{"toString": 0, "x": true}}}
		if v, issues := evaluateStoryExpression(expr{"!": bad}, nil); v != nil || len(issues) != 1 || issues[0]["code"] != "logic_coercion" {
			t.Fatal(op, v, issues)
		}
		for _, rule := range []expr{
			{"!": expr{op: []any{"NaN", 7}}},
			{"!": expr{"and": []any{false, bad}}},
			{"===": []any{expr{op: []any{}}, expr{"/": []any{map[string]int{"min": 1, "max": -1}[op], 0}}}},
		} {
			if v, issues := evaluateStoryExpression(rule, nil); v != true || len(issues) != 0 {
				t.Fatal(rule, v, issues)
			}
		}
		for _, order := range [][]any{{0.0, math.Copysign(0, -1)}, {math.Copysign(0, -1), 0.0}} {
			v, issues := evaluateStoryExpression(expr{op: order}, nil)
			if len(issues) != 0 || math.Signbit(v.(float64)) != (op == "min") {
				t.Fatal(op, v, issues)
			}
		}
	}
}

func TestStoryExpressionDetachedData(t *testing.T) {
	type expr = map[string]any
	same := []any{1}
	data := expr{"a": same, "b": same}
	get := func(s string) expr { return expr{"var": s} }
	for _, name := range []string{"a", "b"} {
		got, issues := evaluateStoryExpression(expr{"===": []any{get("a"), get(name)}}, data)
		if got != (name == "a") || len(issues) != 0 {
			t.Fatal(name, got, issues)
		}
	}
	out, issues := evaluateStoryExpression([]any{get("a"), get("a")}, data)
	if len(issues) != 0 {
		t.Fatal(issues)
	}
	rows := out.([]any)
	rows[0].([]any)[0] = 2
	if same[0] != 1 || rows[1].([]any)[0] != 1 {
		t.Fatal("shared mutable result")
	}
}
