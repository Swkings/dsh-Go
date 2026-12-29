package dsh

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestPluginStyleSDKViews(t *testing.T) {
	raw, err := os.ReadFile("../../sdk/plugin-kit/test/parity/style-inputs.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []struct {
		Name, Budget string
		View, Data   object
	}
	if err = json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatal(err)
	}
	for _, test := range fixtures {
		t.Run(test.Name, func(t *testing.T) {
			out := readOnlyPluginView(test.View, test.Data, test.Budget)
			switch test.Name {
			case "privileged role", "v2 primary becomes outlined":
				if out != nil {
					t.Fatal("reserved UI or action leaked into plugin view")
				}
			case "v1 ignores styles", "unknown version falls back":
				if !reflect.DeepEqual(out, object{"type": "text", "text": "fallback"}) {
					t.Fatal("unknown versions must stay on the v1 profile")
				}
			case "both theme corrections":
				nodes := list(out["children"])
				if len(nodes) != 2 || obj(obj(nodes[0])["style"])["maxLines"] != float64(2) || obj(list(obj(nodes[1])["spans"])[0])["mono"] != true {
					t.Fatal("lost line clamp or span flag")
				}
			case "unknown styles and forbidden geometry":
				data, _ := json.Marshal(out)
				if len(list(out["spans"])) != 1 || strings.Contains(string(data), "href") || strings.Contains(string(data), "position") || strings.Contains(string(data), "opacity") {
					t.Fatal("bad span, link or geometry survived")
				}
			case "binding styles":
				if out["accent"] != "teal" || obj(out["style"])["size"] != "title" || obj(list(out["spans"])[0])["text"] != "bound" {
					t.Fatal("bound style was lost")
				}
			default:
				if out == nil {
					t.Fatal("valid content disappeared")
				}
			}
		})
	}
}

func TestPluginStyleRoleAndBoundaries(t *testing.T) {
	bind := func(name string) object { return object{"$": "data." + name} }
	for _, role := range []string{"approval", "permission", "dialog", "system", "authorization"} {
		raw := object{"type": "text", "v": 2, "text": "unsafe", "role": bind("role")}
		if readOnlyPluginView(raw, object{"role": role}, "panel") != nil {
			t.Fatal("bound reserved role displayed")
		}
	}
	raw := object{"v": 2, "type": "text", "spans": bind("lines")}
	data := object{"lines": []any{object{"text": "visible", "weight": "bold", "size": "omit", "href": "omit", "action": "omit", "italic": true}}}
	if readOnlyPluginView(raw, data, "panel") != nil {
		t.Fatal("rich text requires fallback text")
	}
	raw["text"] = "fallback"
	raw["style"] = object{"maxLines": bind("n"), "card": "omit", "text": "omit", "columns": []any{1, 2}, "position": "omit"}
	data["n"] = 2
	got := readOnlyPluginView(raw, data, "panel")
	if !reflect.DeepEqual(got["style"], object{"maxLines": 2}) || !reflect.DeepEqual(got["spans"], []any{object{"text": "visible", "weight": "bold"}}) {
		t.Fatal("crossed rich span and text field sets")
	}
}

// Adapted from plugin_view_styles_model_test.dart. Raw positions are limited
// per text, but only successfully rendered spans count towards the view.
func TestPluginStyleSpans(t *testing.T) {
	for profile, limit := range map[string]int{"toolCard": 64, "panel": 256} {
		children := []any{}
		for range limit/32 + 1 {
			items := []any{}
			for range 33 {
				items = append(items, object{"text": "x"})
			}
			children = append(children, object{"type": "text", "text": "fallback", "spans": items})
		}
		out := readOnlyPluginView(object{"v": 2, "type": "stack", "children": children}, nil, profile)
		nodes := list(out["children"])
		if len(nodes) != len(children) || out["richTruncated"] != true {
			t.Fatal("span limit discarded fallback text")
		}
		for i, node := range nodes {
			if len(list(obj(node)["spans"])) != min(32, limit-i*32) {
				t.Fatal("incorrect per-view span allowance")
			}
		}
	}
	bind := object{"$": "data.spans"}
	view := object{"v": 2, "type": "text", "text": "fallback", "spans": bind}
	for _, sample := range []struct{ value, want string }{
		{strings.Repeat("x", 5000), strings.Repeat("x", 2000) + "…"},
		{strings.Repeat("x", 1999) + "🖋", strings.Repeat("x", 1999) + "…"},
	} {
		data := object{"spans": []any{object{"text": sample.value}, object{"text": "hidden"}}}
		out := readOnlyPluginView(view, data, "panel")
		spans := list(out["spans"])
		if len(spans) != 1 || obj(spans[0])["text"] != sample.want || out["richTruncated"] != true {
			t.Fatal("wrong UTF-16 budget")
		}
	}
}
