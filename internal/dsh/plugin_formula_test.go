package dsh

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
)

// Use the SDK's shared fixtures and checked-in expected results, including
// the difference between a missing value and a rejected root component.
func TestPluginFormulaSDKViews(t *testing.T) {
	read := func(name string, dest any) {
		t.Helper()
		raw, err := os.ReadFile("../../sdk/plugin-kit/test/parity/controls-" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(raw, dest); err != nil {
			t.Fatal(err)
		}
	}
	var inputs []struct {
		Name, Budget string
		View         object
		Data         any
	}
	var expected map[string]struct {
		Fatal  bool
		Issues []struct{ Message string }
	}
	read("inputs", &inputs)
	read("expected", &expected)
	seen := 0
	for _, test := range inputs {
		if !strings.Contains(test.Name, "formula") {
			continue
		}
		seen++
		t.Run(test.Name, func(t *testing.T) {
			want, ok := expected[test.Name]
			got := readOnlyPluginView(test.View, test.Data, test.Budget)
			if !ok || (got == nil) != want.Fatal {
				t.Fatal("SDK and projection disagree about fatality")
			}
			invalid := false
			for _, issue := range want.Issues {
				if issue.Message == "公式无效或超出上限" {
					invalid = true
				}
			}
			if (got["invalidFormula"] == true) != invalid {
				t.Fatal("wrong formula diagnostic")
			}
			if invalid && got["value"] != "—" && got["text"] != "—" {
				t.Fatal("formula failure needs missing text")
			}
			if test.Name == "formula arithmetic" && got["value"] != float64(8) {
				t.Fatal("SDK value mismatch")
			}
		})
	}
	if seen < 5 {
		t.Fatal("missing SDK formula corpus")
	}
}

// Flutter plugin_controls_model_test.dart and plugin_formula_array_consumer_test.dart.
func TestPluginFormulaArithmetic(t *testing.T) {
	data := object{"a": "3", "b": float64(4), "rows": []any{float64(2), 3}, "signed": " +.25e+1 ", "flag": true, "bad": "0x10"}
	for source, want := range map[string]float64{
		"data.a + data.b * data.rows[0]": 11, "data.b-data.a": 1,
		"clamp(abs(-8), 0, max(2, 5))": 5, "min(9,data.signed)": 2.5,
		"-5 % 3": 1, "-5 % -3": 1, "2*3%4+10/2": 7,
		"\n- .5 +1.e+1\t": 9.5, "data.rows[000001]": 3,
		"1" + strings.Repeat(" ", 255): 1, strings.Repeat("1+", 63) + "+1": 64,
		strings.Repeat("(", 7) + "1" + strings.Repeat(")", 7): 1,
	} {
		if got, ok := pluginFormula(source, data); !ok || got != want {
			t.Errorf("formula %q mismatch", source)
		}
	}
	if zero, ok := pluginFormula("clamp(1,0,-0)", data); !ok || zero != 0 || math.Signbit(zero) {
		t.Fatal("signed zero bounds")
	}
	for _, source := range []string{
		"", "1/0", "1e999", "data.missing", "Math.random()", "while(true){}", "data.a=4", "min(1)", "clamp(1,3,2)",
		"1/(1/0)", "min(1e999,1)", "min(1e308*2,1)", "1%0", "data.flag", "data.bad", "data.rows.length",
		"data.rows.0", "data.rows[0000000]", "data.a+", "abs(1,2)", "max(1,2,3)", "clamp(1,2)", "1.2.3", "1_0", "1\u00a0",
		"a", "x", "pi", "1^2", "sqrt(2)", "if(1,2,3)", "round(1.2)", "data.b>3", "0x10",
		"1" + strings.Repeat(" ", 256), strings.Repeat("1+", 64) + "1", strings.Repeat("(", 8) + "1" + strings.Repeat(")", 8),
	} {
		if _, ok := pluginFormula(source, data); ok {
			t.Errorf("unexpectedly accepted %q", source)
		}
	}
	for _, row := range []struct {
		raw, path string
		want      float64
		valid     bool
	}{
		{`{"rows":[2,3]}`, "data.rows.length", 0, false},
		{`{"rows":[2,3]}`, "data.rows[0]", 2, true},
		{`{"rows":{"length":"2.5"}}`, "data.rows.length", 2.5, true},
		{`{"rows":{"0":2}}`, "data.rows[0]", 2, true},
		{`[2,3]`, "data[0]", 2, true},
	} {
		var raw any
		if err := json.Unmarshal([]byte(row.raw), &raw); err != nil {
			t.Fatal(err)
		}
		if n, ok := pluginFormula(row.path, raw); ok != row.valid || n != row.want {
			t.Fatalf("unexpected result for %q", row.path)
		}
	}
}

func TestPluginFormulaProjection(t *testing.T) {
	formula := func(s string) object { return object{"=": s} }
	values := func(v any) object { return object{"v": 2, "type": "metric", "label": "total", "value": v} }
	data := object{"price": 1024, "token": 777, "hidden": "never-forward"}
	view := values(formula("data.price*2"))
	view["data"] = data
	view["invalidFormula"] = true
	projected := readOnlyPluginView(view, data, "panel")
	if projected["value"] != float64(2048) || projected["invalidFormula"] != nil {
		t.Fatal("wrong value or untrusted formula status")
	}
	wire, _ := json.Marshal(projected)
	for _, s := range []string{"price", "1024", "777", "never-forward", "data", "="} {
		if strings.Contains(string(wire), s) {
			t.Fatal("raw panel data or expression crossed the bridge")
		}
	}
	card := readOnlyPluginView(view, data, "toolCard")
	if card["value"] != "—" || card["invalidFormula"] != true {
		t.Fatal("tool read panel data")
	}
	card = readOnlyPluginView(values(formula("2*3")), nil, "toolCard")
	if card["value"] != float64(6) || card["invalidFormula"] != nil {
		t.Fatal("constant tool formula")
	}
	protected := readOnlyPluginView(values(formula("data.token+1")), data, "panel")
	if protected["value"] != "—" || protected["invalidFormula"] != true {
		t.Fatal("sensitive binding evaluated")
	}
	for _, v := range []object{
		{"type": "metric", "label": "total", "value": formula("1+1")},
		values(object{"=": "1+1", "digits": 1}),
		values(object{"$": "data.a"}),
	} {
		got := readOnlyPluginView(v, object{"a": formula("1+1")}, "panel")
		if got["value"] != nil || got["invalidFormula"] != nil {
			t.Fatal("live grammar or bound formula executed")
		}
	}
	progress := object{"v": 2, "type": "progress", "value": formula("1/0")}
	if out := readOnlyPluginView(progress, nil, "toolCard"); out["value"] != nil || out["invalidFormula"] != true {
		t.Fatal("invalid progress needs missing value")
	}
	chart := object{"v": 2, "type": "chart", "kind": "bar", "series": []any{object{"values": []any{formula("1+2"), formula("1/0")}}}}
	out := readOnlyPluginView(chart, nil, "toolCard")
	points := list(obj(list(out["series"])[0])["values"])
	if len(points) != 2 || points[0] != float64(3) || points[1] != nil || out["invalidFormula"] != true {
		t.Fatal("invalid points must stay gaps")
	}
}
