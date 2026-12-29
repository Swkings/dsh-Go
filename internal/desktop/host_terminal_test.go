package desktop

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"sync/atomic"
	"testing"
)

func TestHostTerminalFiltersRequestsAndPinsConnection(t *testing.T) {
	type object = map[string]any
	var requests, launches atomic.Int32
	var withdrawn atomic.Bool
	s := authenticatedHost(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path == "/dsh-go/v1/capabilities" {
			json.NewEncoder(w).Encode(object{"v": 1, "capabilities": []string{"host-terminal"}})
			return
		}
		var req object
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		args := req["payload"].(object)["args"].(object)
		var result object
		switch req["method"] {
		case "hostTerminal/capabilities":
			if len(args) != 0 {
				t.Error("probe forwarded private arguments")
			}
			result = object{"hostTerminal": !withdrawn.Load()}
		case "hostTerminal/create":
			launches.Add(1)
			want := object{"request": object{"id": "tty", "cols": float64(80), "rows": float64(24)}}
			if !reflect.DeepEqual(args, want) {
				t.Error("forwarded caller input or session arguments")
			}
			result = object{"id": "tty"}
		default:
			t.Error("unknown method")
		}
		json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": req["rpcId"], "result": object{"ok": true, "value": result}})
	})
	connection, _ := s.PromptConnection()
	cap, err := s.Tool(t.Context(), "hostTerminal/capabilities", object{"connection": connection, "localOnly": true})
	if err != nil || cap.(map[string]bool)["hostTerminal"] || requests.Load() != 0 {
		t.Fatal("local Agent crossed to a different Host")
	}
	for _, op := range []string{"write", "resize", "attach", "shells", "follow", "retain"} {
		if _, err = s.Tool(t.Context(), "hostTerminal/"+op, object{"connection": connection}); err == nil {
			t.Fatal("unrestricted Host terminal method", op)
		}
	}
	request := object{"id": "tty", "cols": 80, "rows": 24, "initialInput": "must-not-run", "shellPath": "custom"}
	args := object{"connection": connection, "request": request, "agentId": "unrelated", "attachmentId": "forged"}
	if _, err = s.Tool(t.Context(), "hostTerminal/create", args); err != nil || launches.Load() != 1 {
		t.Fatal("direct owner denied")
	}
	request["cwd"] = "/private-agent"
	if _, err = s.Tool(t.Context(), "hostTerminal/create", args); err == nil {
		t.Fatal("local directory sent to another Host")
	}
	delete(request, "cwd")
	withdrawn.Store(true)
	if _, err = s.Tool(t.Context(), "hostTerminal/create", args); err == nil || launches.Load() != 1 {
		t.Fatal("missing capability was cached")
	}
	s.Disconnect()
	if _, err = s.Tool(t.Context(), "hostTerminal/create", args); !errors.Is(err, errDisconnected) {
		t.Fatal("accepted a stale launch")
	}
}
