package dsh

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPluginViewProfileBudgets(t *testing.T) {
	leaf := object{"type": "text", "text": "ok"}
	nested := any(leaf)
	for range 6 {
		nested = object{"type": "stack", "children": []any{nested}}
	}
	deep := any("end")
	for range 64 {
		deep = []any{deep}
	}
	children := func(n int) []any {
		result := make([]any, n)
		for i := range result {
			result[i] = leaf
		}
		return result
	}
	many := object{"type": "row", "children": children(14)}
	for _, tc := range []struct {
		view        any
		card, panel bool
	}{
		{leaf, true, true}, {nested, false, true},
		{object{"type": "stack", "unused": deep, "children": []any{leaf}}, false, false},
		{object{"type": "text", "text": "ok", "unused": strings.Repeat("字", 3000)}, false, true},
		{object{"type": "text", "text": "ok", "unused": strings.Repeat("字", 11000)}, false, false},
		{object{"type": "stack", "children": children(17)}, false, true},
		{object{"type": "stack", "children": []any{many, many, many}}, false, true},
		{object{"type": "emptyState", "title": "Empty"}, false, false},
		{object{"v": float64(2), "type": "emptyState", "title": "Empty"}, true, true},
		{object{"v": 2, "type": "gallery", "items": children(9)}, false, true},
		{object{"v": 2, "type": "gallery", "items": children(25)}, false, false},
		{object{"type": "actions", "items": []any{object{"action": "send"}}}, false, false},
		{object{"v": 2, "type": "form", "children": []any{leaf}}, false, false},
		{object{"type": "text", "text": strings.Repeat("<", 1000)}, true, true},
		{`{"type":"metric"}`, true, true}, {"bad", false, false},
	} {
		if (readOnlyPluginView(tc.view, nil, "toolCard") != nil) != tc.card || (readOnlyPluginView(tc.view, nil, "panel") != nil) != tc.panel {
			t.Fatalf("unexpected budget for %T, want %v/%v", tc.view, tc.card, tc.panel)
		}
	}
}

func TestPluginViewProjectionAndBindings(t *testing.T) {
	// Usage view from examples/plugins/dsh-go-example-usage/lib/view.js.
	bind := func(path string) object { return object{"$": "data." + path} }
	data := object{
		"today":  object{"total": "1.2k", "unused": "omit-me"},
		"week":   object{"labels": []any{"Mon", "Tue"}, "values": []any{1, 2}},
		"models": []any{object{"title": "model", "action": object{"args": "omit-me"}, "private": "omit-me"}},
		"child":  object{"type": "text", "text": "omit-me"},
		"pass":   bind("today.unused"), "token": "omit-me",
	}
	view := object{"v": float64(2), "type": "stack", "children": []any{
		object{"type": "metric", "label": "Today", "value": bind("today.total")},
		object{"type": "chart", "kind": "bar", "categories": bind("week.labels"), "series": []any{object{"name": "tokens", "values": bind("week.values")}}},
		object{"type": "list", "items": bind("models")},
		object{"type": "keyValue", "items": []any{[]any{"A", bind("today.total")}, []any{"Token", "omit-me"}, []any{"B", bind("token")}}},
		object{"type": "actions", "items": []any{object{"action": "omit-me"}}},
		object{"type": "text", "text": bind("pass")},
		object{"type": "text", "text": bind("models")},
		object{"type": "image", "src": "https://example.invalid/omit-me", "alt": "offline"},
		object{"type": "gallery", "items": []any{object{"src": "asset:omit-me", "action": object{"id": "omit-me"}, "caption": "figure"}}},
		object{"type": "text", "text": "Cookie: omit-me"},
		object{"type": "text", "text": "https://example.invalid/omit-me"},
		object{"type": "metric", "label": "Password:", "value": "omit-me"},
		object{"type": "table", "columns": []any{"API key"}, "rows": []any{[]any{"omit-me"}}},
		object{"type": "stack", "children": bind("child")},
		object{"type": "emptyState", "message": "offline", "title": "Status", "action": object{"label": "omit-me", "action": "send"}},
	}}
	for _, profile := range []string{"toolCard", "panel"} {
		out := readOnlyPluginView(view, data, profile)
		payload, err := json.Marshal(out)
		if err != nil || out == nil {
			t.Fatal("missing plugin view")
		}
		printed := string(payload)
		for _, forbidden := range []string{"omit-me", "action", "data.", "https://", "asset:"} {
			if strings.Contains(printed, forbidden) {
				t.Fatalf("unprojected field in %s", profile)
			}
		}
		if !strings.Contains(printed, "offline") || !strings.Contains(printed, "figure") {
			t.Fatal("missing safe captions")
		}
		for _, marker := range []string{"1.2k", "Mon", "model"} {
			if strings.Contains(printed, marker) != (profile == "panel") {
				t.Fatal("data crossed plugin profiles")
			}
		}
	}
}

func TestPluginViewImageAndRepeatedBindings(t *testing.T) {
	const png = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	for _, src := range []string{png, "data:image/svg+xml;base64,PHN2Zy8+", "data:image/png;base64,PHN2Zy8+", "https://example.invalid/x", "asset:image.png"} {
		image := readOnlyPluginView(object{"type": "image", "src": src, "alt": "desc"}, nil, "toolCard")
		if image["alt"] != "desc" || (src == png && image["src"] != png) || (src != png && image["src"] != nil) {
			t.Fatal("wrong image policy")
		}
	}
	long := object{"type": "text", "text": object{"$": "data.large"}}
	view := object{"type": "stack", "children": []any{long, long, long, long, long}}
	if readOnlyPluginView(view, object{"large": strings.Repeat("x", 20000)}, "panel") != nil {
		t.Fatal("repeated binding over budget")
	}
}
