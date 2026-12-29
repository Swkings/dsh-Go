package dsh

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestPluginChartSDKBindings(t *testing.T) {
	raw, err := os.ReadFile("../../sdk/plugin-kit/test/parity/inputs.json")
	if err != nil {
		t.Fatal(err)
	}
	var inputs []struct {
		Name, Budget string
		View, Data   any
	}
	if err := json.Unmarshal(raw, &inputs); err != nil {
		t.Fatal(err)
	}
	for _, test := range inputs {
		if test.Name != "bindings" {
			continue
		}
		view := readOnlyPluginView(test.View, test.Data, test.Budget)
		node := obj(list(view["children"])[2])
		if !reflect.DeepEqual(node["categories"], obj(test.Data)["days"]) || !reflect.DeepEqual(obj(list(node["series"])[0])["values"], obj(test.Data)["cost"]) {
			t.Fatal("chart did not preserve the SDK panel's labels, cost and gap")
		}
		for _, profile := range []string{"toolCard", "panel"} {
			data := test.Data
			if profile == "panel" {
				data = nil
			}
			node = readOnlyPluginView(list(obj(test.View)["children"])[2], data, profile)
			if !reflect.DeepEqual(node["categories"], []any{}) {
				t.Fatal("unresolved categories must render as an empty chart")
			}
		}
		return
	}
	t.Fatal("missing SDK binding fixture")
}

func TestPluginChartProjection(t *testing.T) {
	bind := func(name string) object { return object{"$": "data." + name} }
	data := object{
		"rows": []any{
			object{"name": "week", "values": []any{1, 2, nil}, "axis": "omit", "kind": "omit", "data": "omit", "points": "omit"},
			object{"name": "Token", "values": []any{"omit"}},
			[]any{1, object{"name": "omit"}, []any{"omit"}},
		},
		"other": "omit",
	}
	raw := object{"v": 2, "type": "chart", "categories": []any{"a", "b", "c"}, "series": bind("rows"),
		"stacked": true, "data": bind("other"), "items": "omit", "unitRight": "omit", "values": []any{"omit"}}
	out := readOnlyPluginView(raw, data, "panel")
	payload, err := json.Marshal(out)
	if err != nil || strings.Contains(string(payload), "omit") || len(out) != 4 {
		t.Fatal("model-only fields, private rows or unused fallback values crossed the view boundary")
	}
	rows := list(out["series"])
	if len(rows) != 3 || obj(rows[0])["name"] != "week" || rows[1] != nil || !reflect.DeepEqual(rows[2], []any{1, nil, nil}) {
		t.Fatal("valid series must survive without nested objects or arrays in cells")
	}
	raw["series"] = bind("absent")
	if series := readOnlyPluginView(raw, data, "panel")["series"]; !reflect.DeepEqual(series, []any{}) {
		t.Fatal("missing bound series must not select the fallback values")
	}
	delete(raw, "series")
	raw["values"] = []any{object{"=": "2+2"}, object{"=": "1/0"}, bind("missing")}
	out = readOnlyPluginView(raw, data, "panel")
	if !reflect.DeepEqual(out["values"], []any{float64(4), nil, nil}) || out["invalidFormula"] != true {
		t.Fatal("v2 scalar points lost formula or gap semantics")
	}
	raw["categories"] = []any{"Token"}
	if readOnlyPluginView(raw, data, "panel") != nil {
		t.Fatal("private category label retained its values")
	}
}
