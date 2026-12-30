package dsh

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
)

const pickedRoom = "home & one"

func roomClient(t *testing.T, scenario string) (*Client, *atomic.Int32) {
	t.Helper()
	var creates, reads atomic.Int32
	credential := uuid()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" && r.URL.Query().Get("token") == credential {
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: credential})
			http.Redirect(w, r, "/", 303)
			return
		}
		if cookie, err := r.Cookie("dsh-auth-test"); err != nil || cookie.Value != credential {
			t.Error("missing owner login")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			switch r.URL.Path {
			case companionPath:
				read := reads.Add(1)
				if scenario == "forbidden" {
					w.WriteHeader(403)
					return
				}
				if scenario == "changed" && read == 2 {
					io.WriteString(w, `{"storeId":"other","revision":1}`)
					return
				}
				io.WriteString(w, `{"storeId":"home","revision":1}`)
			case companionPath + "/prompt-context":
				if q := r.URL.Query(); len(q) != 1 || q.Get("sessionId") != pickedRoom {
					t.Error("incorrect session query")
				}
				result := object{"v": 1, "supported": true, "sessionId": pickedRoom, "instanceId": "agent", "profileRevision": 0, "memoryMode": "query", "phoneMemory": true}
				switch scenario {
				case "rebound":
					if reads.Load() > 2 {
						result["memoryMode"] = "phone"
					}
				case "bound":
					result["memoryMode"] = "phone"
				case "stale":
					result["sessionId"] = "another"
				case "automatic":
					result["memoryMode"] = "automatic"
				case "missing":
					w.WriteHeader(404)
					return
				case "malformed":
					delete(result, "instanceId")
				case "denied":
					w.WriteHeader(403)
					io.WriteString(w, `{"error":{"code":"companion/forbidden","message":"private"}}`)
					return
				}
				json.NewEncoder(w).Encode(result)
			default:
				t.Error("unexpected bridge read")
			}
			return
		}
		var rpc object
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&rpc) != nil || r.URL.Path != "/api/"+str(rpc["method"]) {
			t.Error("unexpected bridge mutation")
			return
		}
		args := obj(obj(rpc["payload"])["args"])
		var result object
		switch rpc["method"] {
		case "agentPresets/list":
			full := object{"id": "dsh-go-companion-full"}
			if scenario == "broken" {
				full["broken"] = "private"
			}
			if scenario == "ordinary" {
				full["id"] = "standard"
			}
			result = object{"presets": []object{full}}
		case "session/list":
			result = object{"items": []object{
				{"sessionId": "child", "origin": "subagent"},
				{"sessionId": "fork", "parentSessionId": "other"},
				{"sessionId": "side", "origin": "side"},
				{"sessionId": "normal", "projections": object{"values": object{"agentPreset": "standard"}}},
				{"sessionId": "cold", "updatedAt": 7, "running": true},
				{"sessionId": pickedRoom, "updatedAt": 8, "projections": object{"values": object{"agentPreset": "dsh-go-companion-full", "title": "Room", "private": "omit"}}},
			}}
		case "session/projections":
			id := obj(args["request"])["sessionId"]
			if id != "cold" && id != pickedRoom {
				t.Error("unrelated session probed")
			}
			fields := object{"agentPreset": "dsh-go-companion-full", "title": "Cold", "private": "omit"}
			if scenario == "switched" {
				fields["agentPreset"] = "standard"
			}
			result = object{"values": fields}
		case "session/create":
			creates.Add(1)
			if !reflect.DeepEqual(args, object{"request": object{"agentPreset": "dsh-go-companion-full"}}) {
				t.Error("unsafe creation payload")
			}
			result = object{"sessionId": pickedRoom, "agentPreset": "dsh-go-companion-full"}
			if scenario == "fallback" {
				result["agentPreset"] = "standard"
			}
		default:
			t.Error("unexpected Host mutation")
		}
		json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": rpc["rpcId"], "result": object{"ok": true, "value": result}})
	}))
	t.Cleanup(server.Close)
	client, err := Login(t.Context(), server.URL, credential)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return client, &creates
}

func TestCheckAlertRoom(t *testing.T) {
	for _, tc := range []struct {
		scenario, id string
		ok           bool
	}{
		{"", pickedRoom, true},
		{"", "normal", false},
		{"bound", pickedRoom, false},
		{"changed", pickedRoom, false},
		{"switched", pickedRoom, false},
		{"forbidden", pickedRoom, false},
		{"paired", pickedRoom, false},
	} {
		t.Run(tc.scenario+"-"+tc.id, func(t *testing.T) {
			c, creates := roomClient(t, tc.scenario)
			c.paired = tc.scenario == "paired"
			if err := c.CheckAlertRoom(t.Context(), tc.id); (err == nil) != tc.ok || creates.Load() != 0 {
				t.Fatal("unexpected alert room access", err)
			}
		})
	}
}

func TestCompanionRooms(t *testing.T) {
	c, creates := roomClient(t, "")
	body := object{"storeId": "home", "sessionId": pickedRoom, "agentPreset": "standard", "autoApprove": true, "phoneMemory": "ignore"}
	result, err := c.Companion(t.Context(), "rooms", body)
	want := []object{
		{"id": pickedRoom, "title": "Room", "updatedAt": int64(8), "running": false, "blank": false},
		{"id": "cold", "title": "Cold", "updatedAt": int64(7), "running": true, "blank": false},
	}
	if err != nil || !reflect.DeepEqual(result, object{"rooms": want}) {
		t.Fatal("wrong room listing", err, result)
	}
	for _, op := range []string{"openRoom", "createRoom"} {
		result, err = c.Companion(t.Context(), op, body)
		if err != nil || !reflect.DeepEqual(result, object{"sessionId": pickedRoom}) {
			t.Fatal(op, err, result)
		}
	}
	if _, err = c.CreateWithPreset(t.Context(), "", "", "dsh-go-companion-full"); err == nil || creates.Load() != 1 {
		t.Fatal("ordinary chat exposed companion preset")
	}
}

func TestCompanionRoomRefusal(t *testing.T) {
	for _, tc := range []struct {
		scenario, op, id, want string
		creates                int32
	}{
		{"paired", "rooms", "", "companion/full-unavailable", 0},
		{"forbidden", "createRoom", "", "companion/forbidden", 0},
		{"ordinary", "createRoom", "", "companion/full-unavailable", 0},
		{"broken", "createRoom", "", "companion/full-unavailable", 0},
		{"fallback", "createRoom", "", "companion/full-unavailable", 1},
		{"changed", "createRoom", "", "companion/store-changed", 1},
		{"wrong-store", "createRoom", "", "companion/store-changed", 0},
		{"bound", "openRoom", pickedRoom, "companion/phone-bound", 0},
		{"switched", "openRoom", pickedRoom, "companion/wrong-session", 0},
		{"stale", "openRoom", pickedRoom, "companion/wrong-session", 0},
		{"missing", "openRoom", pickedRoom, "companion/full-unavailable", 0},
		{"malformed", "openRoom", pickedRoom, "companion/full-unavailable", 0},
		{"denied", "openRoom", pickedRoom, "companion/forbidden", 0},
		{"fork", "openRoom", "fork", "companion/wrong-session", 0},
		{"child", "openRoom", "child", "companion/wrong-session", 0},
		{"empty", "openRoom", "", "companion/invalid-request", 0},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			c, creates := roomClient(t, tc.scenario)
			c.paired = tc.scenario == "paired"
			body := object{"storeId": "home", "sessionId": tc.id}
			if tc.scenario == "wrong-store" {
				body["storeId"] = "other"
			}
			got, err := c.Companion(t.Context(), tc.op, body)
			if got != nil || err == nil || err.Error() != tc.want || creates.Load() != tc.creates {
				t.Fatal(got, err, creates.Load())
			}
		})
	}
}
