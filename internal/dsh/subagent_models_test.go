package dsh

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func subagentGroup(provider string, models ...string) object {
	group := object{"id": provider, "name": "Test provider"}
	for _, id := range models {
		group["models"] = append(list(group["models"]), object{"id": id, "name": "Test model"})
	}
	return group
}

func TestSubagentModelSelection(t *testing.T) {
	view := subagentFixture(t, subagentModelsNS)
	user, current := obj(view["user"]), obj(view["value"])
	first := object{"provider": "p", "model": "a"}
	second := object{"provider": "q", "model": "a"}
	enable := object{"op": "set", "path": []any{"enabled"}, "value": true}
	allowed := func(routes ...any) object {
		return object{"op": "set", "path": []any{"allowedModels"}, "value": routes}
	}
	// The same mutation order as engine_settings_pages_test.dart. Disabling
	// returns to the inherited switch and must not erase the saved route.
	expected := [][]any{
		{enable, allowed(first)},
		{allowed(first, second)},
		{allowed(first)},
		{object{"op": "unset", "path": []any{"enabled"}}},
		{enable},
	}
	writes, catalogReads := 0, 0
	c := profileClient(t, func(method string, args object) object {
		switch method {
		case "settings/describe":
			return object{"ok": true, "value": object{"writable": true, "namespaces": []any{view}}}
		case "models/catalog":
			catalogReads++
			groups := []any{subagentGroup("p", "a", "a"), subagentGroup("q", "a")}
			if writes >= 2 {
				groups = groups[:1]
			}
			return object{"ok": true, "value": object{"groups": groups}}
		case "settings/mutate":
			if writes >= len(expected) || args["ns"] != subagentModelsNS || args["expectedRevision"] != float64(writes) || !reflect.DeepEqual(args["ops"], expected[writes]) {
				t.Fatal("wrong model operation", writes)
			}
			for _, raw := range list(args["ops"]) {
				op := obj(raw)
				key := str(list(op["path"])[0])
				if op["op"] == "unset" {
					delete(user, key)
					current[key] = obj(view["base"])[key]
				} else {
					user[key], current[key] = op["value"], op["value"]
				}
			}
			writes++
			view["revision"] = float64(writes)
			return object{"ok": true, "value": view}
		default:
			t.Fatal("unexpected endpoint")
		}
		return nil
	})
	ctx := t.Context()
	state, err := c.ReadSubagentModels(ctx, false)
	if err != nil || state.Enabled || !state.Writable || catalogReads != 0 || writes != 0 {
		t.Fatal("initial state", err)
	}
	pending, err := c.ReadSubagentModels(ctx, true)
	if err != nil || len(pending.Catalog) != 2 || pending.Enabled || catalogReads != 1 || writes != 0 {
		t.Fatal("pending state", err)
	}
	edit := func(kind, provider string, want error) {
		t.Helper()
		var route SubagentRoute
		if provider != "" {
			route = SubagentRoute{provider, "a"}
		}
		changed, err := c.EditSubagentModels(ctx, state.Revision, kind, route)
		if err != want {
			t.Fatal("wrong result", kind, err)
		}
		if err == nil {
			state = changed
		}
	}
	edit("enable", "", errSettingRejected)
	edit("add", "missing", errSettingConflict)
	edit("add", "p", nil)
	edit("add", "p", errSettingRejected)
	edit("add", "q", nil)
	if len(state.AllowedModels) != 2 || len(state.Catalog) != 1 {
		t.Fatal("catalog removal discarded a route")
	}
	edit("remove", "q", nil)
	edit("remove", "p", errSettingRejected)
	edit("disable", "", nil)
	if state.Enabled || len(state.AllowedModels) != 1 || state.Catalog != nil {
		t.Fatal("disabled selection lost history")
	}
	edit("enable", "", nil)
	if !state.Enabled || writes != len(expected) {
		t.Fatal("saved list was not reused")
	}
}

func TestSubagentModelAuthority(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(view, desc object)
		want   error
	}{
		{"read-only", func(_, d object) { d["writable"] = false }, errProfileReadOnly},
		{"namespace", func(v, _ object) { v["writable"] = false }, errProfileReadOnly},
		{"override", func(v, _ object) { obj(v["value"])["enabled"] = true }, errProfileReadOnly},
		{"removed", func(_, d object) { d["namespaces"] = []any{} }, errSettingConflict},
		{"revision", func(v, _ object) { v["revision"] = float64(3) }, errSettingConflict},
		{"secret", func(v, _ object) { v["secrets"] = []any{object{"path": []any{"allowedModels", 0, "model"}}} }, errProfileUnavailable},
		{"role", func(v, _ object) {
			refs, a, _ := settingSchema(v, "allowedModels")
			item := refs.resolve(a["inner"])
			model := refs.resolve(obj(item["dict"])["model"])
			obj(model["meta"])["role"] = "credential-ref"
		}, errProfileUnavailable},
		{"schema", func(v, _ object) { _, a, _ := settingSchema(v, "allowedModels"); a["inner"] = nil }, errProfileUnavailable},
		{"type", func(v, _ object) {
			_, node, _ := settingSchema(v, "enabled")
			node["type"] = "number"
			obj(v["value"])["enabled"] = float64(1)
		}, errProfileUnavailable},
		{"additional data", func(v, _ object) {
			obj(v["value"])["allowedModels"] = []any{object{"model": "a", "provider": "p", "unknown": true}}
		}, errProfileUnavailable},
		{"duplicates", func(v, _ object) {
			route := object{"model": "a", "provider": "p"}
			obj(v["value"])["allowedModels"] = []any{route, route}
		}, errProfileUnavailable},
		{"sensitive", func(v, _ object) {
			obj(v["value"])["allowedModels"] = []any{object{"model": "a", "provider": "password=fixture"}}
		}, errProfileUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := subagentFixture(t, subagentModelsNS)
			desc := object{"writable": true, "namespaces": []any{view}}
			tc.mutate(view, desc)
			c := profileClient(t, func(method string, _ object) object {
				if method != "settings/describe" {
					t.Fatal("unauthorized operation", method)
				}
				return object{"ok": true, "value": desc}
			})
			if _, err := c.EditSubagentModels(t.Context(), 0, "add", SubagentRoute{"p", "a"}); err != tc.want {
				t.Fatal("wrong refusal", err)
			}
		})
	}
}

func TestSubagentModelsCatalogProjection(t *testing.T) {
	view := subagentFixture(t, subagentModelsNS)
	missing := false
	c := profileClient(t, func(method string, _ object) object {
		switch method {
		case "settings/describe":
			return object{"ok": true, "value": object{"writable": true, "namespaces": []any{view}}}
		case "models/catalog":
			if missing {
				return nil
			}
			group := subagentGroup("p", "m", "token=fixture")
			group["name"] = "password=fixture"
			return object{"ok": true, "value": object{"groups": []any{group}, "failures": []any{object{"message": "private diagnostic"}}}}
		default:
			t.Fatal("unexpected operation", method)
		}
		return nil
	})
	ctx := t.Context()
	state, err := c.ReadSubagentModels(ctx, true)
	data, _ := json.Marshal(state)
	if err != nil || len(state.Catalog) != 1 || state.Catalog[0].ProviderName != "p" || strings.Contains(string(data), "fixture") || strings.Contains(string(data), "diagnostic") {
		t.Fatal("unsafe catalog", err)
	}
	missing = true
	if state, err := c.ReadSubagentModels(ctx, true); err != nil || !state.CatalogUnavailable || state.Enabled {
		t.Fatal("catalog failure", err)
	}
	if _, err := c.EditSubagentModels(ctx, 0, "add", SubagentRoute{"p", "m"}); err != errSubagentCatalog {
		t.Fatal("added absent model", err)
	}
}

func TestSubagentModelReceipts(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{
		{"lost", errSettingUnknown}, {"stale", errSettingConflict}, {"rejected", errSettingRejected}, {"wrong revision", errSettingUnverified}, {"wrong value", errSettingUnverified},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := subagentFixture(t, subagentModelsNS)
			writes := 0
			c := profileClient(t, func(method string, _ object) object {
				switch method {
				case "settings/describe":
					return object{"ok": true, "value": object{"writable": true, "namespaces": []any{view}}}
				case "models/catalog":
					return object{"ok": true, "value": object{"groups": []any{subagentGroup("p", "m")}}}
				case "settings/mutate":
					writes++
					switch tc.name {
					case "lost":
						return nil
					case "stale", "rejected":
						return object{"ok": false, "error": object{"code": tc.want.Error()}}
					case "wrong value":
						view["revision"] = float64(1)
					}
					return object{"ok": true, "value": object{"ns": subagentModelsNS, "revision": float64(1)}}
				default:
					t.Fatal("unexpected call", method)
				}
				return nil
			})
			_, err := c.EditSubagentModels(t.Context(), 0, "add", SubagentRoute{"p", "m"})
			if err != tc.want || writes != 1 {
				t.Fatal("wrong receipt or replay", err, writes)
			}
		})
	}
}
