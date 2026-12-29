package dsh

import (
	"errors"
	"testing"
)

func TestAgentPresetSelection(t *testing.T) {
	for _, tc := range []struct {
		scenario string
		want     error
		writes   int
	}{
		{"normal", nil, 1},
		{"reset-no-default", errSettingUnverified, 1},
		{"receipt-mismatch", errSettingUnverified, 1},
		{"absent", errProfileReadOnly, 0},
		{"disabled", errProfileReadOnly, 0},
		{"broken", errSettingRejected, 0},
		{"special", errSettingRejected, 0},
		{"not-listed", errSettingRejected, 0},
		{"catalog-changed", errSettingUnverified, 1},
		{"ignored", errSettingUnverified, 1},
		{"stale", errSettingConflict, 1},
		{"unknown", errSettingUnknown, 1},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			writes := 0
			key := defaultPresetKey
			view := profileView(presetNamespace, key)
			view["value"] = object{}
			view["user"] = object{}
			node := object{"type": "string", "meta": object{"disabled": tc.scenario == "disabled"}}
			view["schema"] = object{"type": "object", "dict": object{key: node}}
			rows := []any{
				object{"id": "chat", "isDefault": true},
				object{"id": "minimal", "name": "Minimal", "description": "password="},
				object{"id": "broken", "broken": "oops"},
				object{"id": "dsh-go-diagnostics"},
			}
			c := profileClient(t, func(method string, args object) object {
				switch method {
				case "agentPresets/list":
					return object{"ok": true, "value": object{"presets": rows}}
				case "settings/describe":
					if tc.scenario == "absent" {
						return nil
					}
					return object{"ok": true, "value": object{"namespaces": []any{view}, "writable": true}}
				case "settings/mutate":
					writes++
					ops := list(args["ops"])
					if args["ns"] != presetNamespace || args["expectedRevision"] != float64(3) || len(ops) != 1 {
						t.Fatal("stale registry write")
					}
					op := obj(ops[0])
					receipt := object{"ns": presetNamespace, "revision": float64(4)}
					view["revision"] = float64(4)
					if tc.scenario == "receipt-mismatch" {
						view["revision"] = float64(5)
					}
					if tc.scenario == "reset-no-default" {
						if op["op"] != "unset" {
							t.Fatal("reset must clear the override")
						}
						obj(rows[0])["isDefault"] = false
						return object{"ok": true, "value": receipt}
					}
					if op["op"] != "set" || op["value"] != "minimal" || len(list(op["path"])) != 1 || list(op["path"])[0] != key {
						t.Fatal("unexpected mutation")
					}
					switch tc.scenario {
					case "stale":
						return object{"ok": false, "error": object{"code": "settings/conflict"}}
					case "unknown":
						return nil
					}
					if tc.scenario != "ignored" {
						view["user"] = object{key: "minimal"}
					}
					if tc.scenario != "catalog-changed" {
						obj(rows[0])["isDefault"] = false
						obj(rows[1])["isDefault"] = true
					}
					return object{"ok": true, "value": receipt}
				}
				t.Fatal("unexpected request", method)
				return nil
			})
			before, err := c.AgentPresets(t.Context())
			if err != nil || len(before.Presets) != 4 || before.Presets[1].Description != "" || !before.Presets[2].Broken || !before.Presets[3].Internal {
				t.Fatal("unavailable or unsafe catalog", err)
			}
			id := "minimal"
			switch tc.scenario {
			case "broken", "not-listed":
				id = tc.scenario
			case "special":
				id = "dsh-go-diagnostics"
			}
			_, err = c.SetDefaultAgentPreset(t.Context(), before.Revision, id, tc.scenario == "reset-no-default")
			if !errors.Is(err, tc.want) || writes != tc.writes {
				t.Fatal("wrong write outcome", err, writes)
			}
		})
	}
}
