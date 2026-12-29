package dsh

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func permissionDescription() (object, object, object) {
	view := object{
		"ns": "permission", "revision": 7,
		"schema": object{"type": "object", "dict": object{"defaultPreset": object{"type": "string"}}},
		"value":  object{}, "user": object{}, "private": "unrelated host configuration",
	}
	desc := object{"writable": true, "namespaces": []any{view}}
	catalog := object{
		"defaultPreset": "workspace-write",
		"options":       []any{object{"value": "workspace-write"}, object{"value": "read-only"}, object{"value": "auto"}},
	}
	return desc, view, catalog
}

func TestPermissionDefaultsCatalog(t *testing.T) {
	ctx := t.Context()
	desc, view, catalog := permissionDescription()
	c := profileClient(t, func(method string, args object) object {
		switch method {
		case "settings/describe":
			return object{"ok": true, "value": desc}
		case "permissionPresets/catalog":
			return object{"ok": true, "value": catalog}
		default:
			t.Fatalf("unexpected request %s", method)
			return nil
		}
	})
	s, err := c.PermissionDefaults(ctx)
	if err != nil || !s.Writable || len(s.Options) != 3 || len(s.DefaultOptions) != 2 || s.Revision != 7 {
		t.Fatal("old catalog must limit Auto to sessions", err)
	}
	for _, value := range []string{"auto", "custom", "unknown", "workspace-write"} {
		if _, err = c.SetPermissionDefault(ctx, 7, value, false); err != errSettingRejected {
			t.Fatal("accepted invalid default", err)
		}
	}
	if _, err = c.SetPermissionDefault(ctx, 7, "", true); err != errSettingRejected {
		t.Fatal("valid default was reset", err)
	}
	if _, err = c.SetPermissionDefault(ctx, 6, "read-only", false); err != errSettingConflict {
		t.Fatal("unnoticed stale revision", err)
	}
	catalog["defaultOptions"] = []any{}
	s, err = c.PermissionDefaults(ctx)
	if err != nil || len(s.DefaultOptions) != 0 || len(s.Options) != 3 {
		t.Fatal("explicitly empty list ignored", err)
	}
	catalog["defaultOptions"] = []any{
		object{"value": "auto"}, object{"value": "x\n/plan"}, object{"value": "token=not-a-key"},
	}
	if _, err = c.SetPermissionDefault(ctx, 7, "read-only", false); err != errSettingRejected {
		t.Fatal("used session list instead of defaultOptions", err)
	}
	catalog["defaultOptions"] = append(list(catalog["defaultOptions"]), object{
		"value": "read-only", "name": "token=not-a-key", "description": "token=not-a-key",
	})
	s, err = c.PermissionDefaults(ctx)
	data, _ := json.Marshal(s)
	if err != nil || len(s.DefaultOptions) != 1 || s.DefaultOptions[0].Value != "read-only" ||
		strings.Contains(string(data), "not-a-key") || strings.Contains(string(data), "unrelated") {
		t.Fatal("unsafe permission projection", err)
	}
	obj(view["schema"])["dict"] = object{"defaultPreset": object{
		"type": "union", "list": []any{object{"type": "const", "value": "workspace-write"}},
	}}
	if _, err = c.SetPermissionDefault(ctx, 7, "read-only", false); err != errSettingRejected {
		t.Fatal("host schema ignored", err)
	}
}

func TestPermissionDefaultsReadOnly(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(object, object)
	}{
		{"no settings", func(d, v object) { delete(d, "namespaces") }},
		{"no permission", func(d, v object) { d["namespaces"] = []any{} }},
		{"host", func(d, v object) { d["writable"] = false }},
		{"namespace", func(d, v object) { v["writable"] = false }},
		{"missing revision", func(d, v object) { delete(v, "revision") }},
		{"unknown schema", func(d, v object) { delete(v, "schema") }},
		{"hidden", func(d, v object) { obj(v["schema"])["meta"] = object{"hidden": true} }},
		{"secret", func(d, v object) { v["secrets"] = []any{object{"path": []string{"defaultPreset"}}} }},
		{"mismatch", func(d, v object) { v["value"] = object{"defaultPreset": "read-only"} }},
	} {
		t.Run(test.name, func(t *testing.T) {
			desc, view, catalog := permissionDescription()
			test.change(desc, view)
			c := profileClient(t, func(method string, _ object) object {
				switch method {
				case "settings/describe":
					return object{"ok": true, "value": desc}
				case "permissionPresets/catalog":
					return object{"ok": true, "value": catalog}
				default:
					t.Fatalf("read-only action %s", method)
					return nil
				}
			})
			state, err := c.PermissionDefaults(t.Context())
			if err != nil || state.Writable || len(state.Options) != 3 {
				t.Fatal("lost session options or exposed edits", err)
			}
			if _, err = c.SetPermissionDefault(t.Context(), 7, "read-only", false); err != errProfileReadOnly {
				t.Fatal("write failure not reported", err)
			}
		})
	}
}

func TestPermissionDefaultsRecovery(t *testing.T) {
	desc, view, catalog := permissionDescription()
	errCatalog := object{"code": "gateway/internal", "message": `permission: unknown default preset "auto"`}
	writes := 0
	c := profileClient(t, func(method string, args object) object {
		switch method {
		case "settings/describe":
			return object{"ok": true, "value": desc}
		case "permissionPresets/catalog":
			if errCatalog != nil {
				return object{"ok": false, "error": errCatalog}
			}
			return object{"ok": true, "value": catalog}
		case "settings/mutate":
			writes++
			expected := object{
				"ns": "permission", "expectedRevision": float64(7),
				"ops": []any{object{"op": "unset", "path": []any{"defaultPreset"}}},
			}
			if !reflect.DeepEqual(args, expected) {
				t.Fatal("unexpected reset scope")
			}
			errCatalog = nil
			view["user"], view["value"], view["revision"] = object{}, object{}, 8
			return object{"ok": true, "value": view}
		default:
			t.Fatalf("unexpected operation %s", method)
			return nil
		}
	})
	ctx := t.Context()
	if _, err := c.PermissionDefaults(ctx); err != errProfileUnavailable {
		t.Fatal("no stored Auto", err)
	}
	view["value"] = object{"defaultPreset": "auto"}
	s, err := c.PermissionDefaults(ctx)
	if err != nil || !s.InvalidDefault || s.Writable {
		t.Fatal("must not reset deployment configuration", err)
	}
	view["user"] = object{"defaultPreset": "auto"}
	errCatalog["code"] = "offline"
	if _, err := c.PermissionDefaults(ctx); err != errProfileUnavailable {
		t.Fatal("unrelated error offered a reset", err)
	}
	errCatalog["code"] = "internal"
	s, err = c.PermissionDefaults(ctx)
	if err != nil || !s.Writable || !s.InvalidDefault || writes != 0 {
		t.Fatal("recovery unavailable or changed settings before confirmation", err)
	}
	if _, err = c.SetPermissionDefault(ctx, 7, "read-only", false); err != errSettingRejected {
		t.Fatal("invalid preset overwritten", err)
	}
	if _, err = c.SetPermissionDefault(ctx, 7, "read-only", true); err != errSettingRejected {
		t.Fatal("ambiguous recovery action accepted", err)
	}
	s, err = c.SetPermissionDefault(ctx, 7, "", true)
	if err != nil || s.InvalidDefault || !s.Writable || s.DefaultPreset != "workspace-write" || writes != 1 {
		t.Fatal("failed recovery", err)
	}
}

func TestPermissionDefaultsWriteFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{
		{"lost", errSettingUnknown}, {"gateway/forbidden", errProfileReadOnly}, {"settings/conflict", errSettingConflict},
		{"settings/rejected", errSettingRejected}, {"missing receipt", errSettingUnverified},
		{"no user change", errSettingUnverified}, {"wrong catalog", errSettingUnverified}, {"newer revision", errSettingUnverified},
	} {
		t.Run(tc.name, func(t *testing.T) {
			desc, view, catalog := permissionDescription()
			writes := 0
			c := profileClient(t, func(method string, args object) object {
				switch method {
				case "settings/describe":
					return object{"ok": true, "value": desc}
				case "permissionPresets/catalog":
					return object{"ok": true, "value": catalog}
				case "settings/mutate":
					writes++
					expected := object{
						"ns": "permission", "expectedRevision": float64(7),
						"ops": []any{object{"op": "set", "path": []any{"defaultPreset"}, "value": "read-only"}},
					}
					if !reflect.DeepEqual(args, expected) {
						t.Fatal("unexpected write scope")
					}
					view["user"] = object{"defaultPreset": "read-only"}
					view["value"], view["revision"] = view["user"], 8
					catalog["defaultPreset"] = "read-only"
					switch tc.name {
					case "lost":
						return nil
					case "missing receipt":
						return object{"ok": true}
					case "no user change":
						view["user"] = object{}
					case "wrong catalog":
						catalog["defaultPreset"] = "workspace-write"
					case "newer revision":
						view["revision"] = 9
					default:
						return object{"ok": false, "error": object{"code": tc.name, "message": "private diagnostics"}}
					}
					return object{"ok": true, "value": object{"ns": "permission", "revision": 8}}
				}
				t.Fatalf("unexpected %s", method)
				return nil
			})
			if _, err := c.SetPermissionDefault(t.Context(), 7, "read-only", false); err != tc.want || writes != 1 {
				t.Fatal("lost error or write retried", err)
			}
		})
	}
}
