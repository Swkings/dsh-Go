package dsh

import (
	"errors"
	"reflect"
	"testing"
)

func TestOrdinarySessionPreset(t *testing.T) {
	full := object{"id": "dsh-go-companion-full", "isDefault": true}
	regular := object{"id": "standard", "isDefault": true}
	minimal := object{"id": "minimal"}
	broken := object{"id": "broken", "broken": "unavailable"}
	for _, tc := range []struct {
		name                         string
		catalog                      []object
		workspace, requested, actual string
		want                         error
	}{
		{"only internal default", []object{full, broken}, "", "", "", errChatOptionInvalid},
		{"only internal workspace", []object{full}, "work", "", "", errChatOptionInvalid},
		{"visible alternative workspace", []object{full, broken, minimal}, "work", "minimal", "minimal", nil},
		{"default changed", []object{regular}, "", "", "dsh-go-companion-full", ErrChatPresetUnconfirmed},
		{"internal workspace reply", []object{regular}, "work", "", "dsh-go-diagnostics", ErrChatPresetUnconfirmed},
		{"ordinary default without echo", []object{regular}, "", "", "", nil},
		{"old host", nil, "", "", "", nil},
		{"old host workspace", nil, "work", "", "", nil},
		{"legacy internal reply", nil, "", "", "dsh-go-companion-full", ErrChatPresetUnconfirmed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			catalogReads, creates := 0, 0
			c := profileClient(t, func(method string, args object) object {
				if method == "agentPresets/list" {
					catalogReads++
					if tc.catalog == nil {
						return object{"ok": false, "error": object{"code": "rpc/method-not-found"}}
					}
					return object{"ok": true, "value": object{"presets": tc.catalog}}
				}
				req := object{"cwd": "project"}
				if tc.workspace != "" {
					req["workspaceId"] = tc.workspace
				}
				if tc.requested != "" {
					req["agentPreset"] = tc.requested
				}
				creates++
				if method != "session/create" || creates != 1 || !reflect.DeepEqual(args, object{"request": req}) {
					t.Error("unexpected creation", method, args)
				}
				result := object{"sessionId": "new"}
				if tc.actual != "" {
					result["agentPreset"] = tc.actual
				}
				return object{"ok": true, "value": result}
			})
			var id string
			var err error
			if tc.workspace != "" {
				id, err = c.Create(t.Context(), "project", tc.workspace)
			} else {
				id, err = c.CreateWithPreset(t.Context(), "project", "", "")
			}
			wantID, wantCreates := "new", 1
			if tc.want != nil {
				wantID = ""
			}
			if tc.want == errChatOptionInvalid {
				wantCreates = 0
			}
			if id != wantID || catalogReads != 1 || creates != wantCreates || !errors.Is(err, tc.want) {
				t.Fatal(id, err, catalogReads, creates)
			}
		})
	}
}
