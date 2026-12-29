package dsh

import (
	"reflect"
	"strings"
	"testing"
)

func TestPluginBinding(t *testing.T) {
	data := object{
		"rows": []any{object{"值": 0}, false, nil},
		"0":    "index", "00": "key", "copy": object{"$": "data.rows[0]"},
	}
	for path, want := range map[string]any{
		"data": data, "data.rows[0].值": 0, "data.rows.+1": false,
		"data[00]": "index", "data.00": "key", "data.copy": data["copy"],
		"data.rows[2]": nil, "data.rows.-1": nil, "data.rows[3]": nil,
		"data.rows[1].child": nil, "data.rows.bad": nil, "data[99999999999999999999]": nil,
		"data.rows[+1]": nil, "data.rows[0]值": nil, "data..rows": nil, "data.": nil,
		"data.missing": nil, "other": nil, "data0": nil,
	} {
		if got := pluginBinding(data, path); !reflect.DeepEqual(got, want) {
			t.Errorf("wrong binding for %q", path)
		}
	}
	var nested any = true
	for range 17 {
		nested = []any{nested}
	}
	if pluginBinding(nested, "data"+strings.Repeat("[0]", 16)) == nil || pluginBinding(nested, "data"+strings.Repeat("[0]", 17)) != nil {
		t.Fatal("incorrect binding depth limit")
	}
}
