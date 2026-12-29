package dsh

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDeleteListedInventory(t *testing.T) {
	row := object{"sessionId": "x", "running": false, "blank": false}
	for _, tc := range []struct {
		name  string
		items []object
		code  string
	}{
		{"list failed", nil, "inventory-unavailable"},
		{"missing", []object{}, "inventory-changed"},
		{"duplicate", []object{row, row}, "inventory-changed"},
		{"subagent", []object{{"sessionId": "x", "running": false, "blank": false, "origin": "subagent"}}, "inventory-changed"},
		{"running", []object{{"sessionId": "x", "running": true, "blank": false}}, "session-active"},
		{"blank", []object{{"sessionId": "x", "running": false, "blank": true}}, "inventory-changed"},
		{"unknown activity", []object{{"sessionId": "x", "blank": false}}, "inventory-changed"},
		{"unknown content", []object{{"sessionId": "x", "running": false}}, "inventory-changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/session/list" {
					t.Error("sent a request for an ineligible conversation")
					return
				}
				id, _ := readCall(t, r)
				json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": object{"ok": true, "value": object{"items": tc.items}}})
			})
			if got := c.DeleteListed(t.Context(), "x"); got != tc.code {
				t.Errorf("got %s, want %s", got, tc.code)
			}
		})
	}
}

func TestDeleteListedReceipt(t *testing.T) {
	for _, tc := range []struct {
		name        string
		capability  string
		status      int
		reply, code string
	}{
		{"unsupported", `{"version":1,"supported":false}`, 0, "", "unavailable"},
		{"invalid capability", `{"version":1,"supported":"true"}`, 0, "", "check-unavailable"},
		{"missing capability", `<html>`, 0, "", "check-unavailable"},
		{"active", "", 409, `{"error":{"code":"session-active"}}`, "session-active"},
		{"scheduled", "", 409, `{"error":{"code":"session-related"}}`, "session-related"},
		{"owned", "", 409, `{"error":{"code":"writer-held","message":"private"}}`, "writer-held"},
		{"invalid code", "", 409, `{"error":{"code":"deleted","message":"private"}}`, "refused"},
		{"lost", "", 502, `gateway`, "connection-lost"},
		{"wrong id", "", 200, `{"deleted":true,"sessionId":"root"}`, "protocol-error"},
		{"confirmed", "", 200, `{"deleted":true,"sessionId":"branch"}`, "deleted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var posts atomic.Int32
			c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/session/list":
					id, _ := readCall(t, r)
					rows := []object{{"sessionId": "root", "running": true, "blank": false}, {"sessionId": "branch", "running": false, "blank": false, "parentSessionId": "root"}}
					json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": object{"ok": true, "value": object{"items": rows}}})
				case "/dsh-go/v1/sessions/deletion":
					if r.Method != http.MethodGet {
						t.Error("invalid probe")
					}
					if tc.capability != "" {
						w.Write([]byte(tc.capability))
					} else {
						w.Write([]byte(`{"version":1,"supported":true}`))
					}
				case "/dsh-go/v1/sessions/delete":
					posts.Add(1)
					var body object
					if tc.status == 0 || r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil || !reflect.DeepEqual(body, object{"sessionId": "branch"}) {
						t.Error("unexpected destructive request")
						return
					}
					w.WriteHeader(tc.status)
					w.Write([]byte(tc.reply))
				default:
					t.Error("unexpected fallback")
				}
			})
			if got := c.DeleteListed(t.Context(), "branch"); got != tc.code || posts.Load() > 1 {
				t.Errorf("got %s, want %s, requests %d", got, tc.code, posts.Load())
			}
		})
	}
}

func TestDeleteSessionID(t *testing.T) {
	c := fixture(t, func(http.ResponseWriter, *http.Request) { t.Error("invalid identifier reached Host") })
	for _, id := range []string{"", "x\ny", strings.Repeat("🌱", 129)} {
		if err := c.Delete(t.Context(), id); err == nil || err.Error() != "dsh/invalid-session-id" {
			t.Error("expected bridge-compatible identifier validation")
		}
	}
}
