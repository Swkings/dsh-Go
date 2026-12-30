package dsh

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"sync/atomic"
	"testing"
)

// The durable audit id, wire event id and local occurrence are distinct.
func TestCompanionTaskApproval(t *testing.T) {
	for _, tc := range []struct {
		name, change, decision string
		want                   error
	}{
		{"notes", "", "allowed-once", nil},
		{"sheet", "", "rejected", nil},
		{"other agent", "agent", "", errNotPending},
		{"other call", "call", "", errNotPending},
		{"other tool", "tool", "", errNotPending},
		{"question", "question", "", errNotPending},
		{"other step", "step", "", errTaskConflict},
		{"paused notes", "pause", "rejected", errTaskConflict},
		{"cancelled", "cancelled", "allowed-once", errTaskConflict},
		{"not waiting", "running", "allowed-once", errTaskConflict},
		{"new revision", "revision", "allowed-once", errTaskConflict},
		{"new audit", "audit", "allowed-once", errTaskConflict},
		{"new wire event", "wire", "allowed-once", errTaskConflict},
		{"new execution", "execution", "allowed-once", errTaskExecution},
		{"wrong mode", "", "next", errTaskInvalid},
		{"wire instead of occurrence", "forged", "allowed-once", errNotPending},
		{"recycled wire event", "recycled", "allowed-once", errNotPending},
		{"reconnected", "reconnected", "rejected", errNotPending},
		{"lost reply", "lost", "rejected", errTaskUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind, step, tool := notesTask, "writePage", "companion.notes.writePage"
			if tc.name == "sheet" {
				kind, step, tool = receiptTask, "writeSheet", "companion.receipts.writeSheet"
			}
			approval := object{"taskRev": 2.0, "stepKey": step, "agentId": "agent", "eventId": "wire", "approvalId": "audit", "callId": nil}
			if tc.change == "call" {
				approval["callId"] = "bound"
			}
			if tc.change == "step" {
				approval["stepKey"] = "readInputs"
			}
			p := object{"kind": kind, "hostStoreId": "tasks", "taskId": "one", "hostExecutionId": "run", "expectedTaskRev": 2, "approval": approval}
			var reads, replies atomic.Int32
			c := taskHost(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/$events/result" {
					replies.Add(1)
					id, args := readCall(t, r)
					if reads.Load() != 2 || args["clientId"] != "live" || args["eventId"] != "wire" ||
						obj(args["outcome"])["value"] != tc.decision {
						t.Error("decision did not follow a fresh task read on its original event")
					}
					if tc.change == "lost" {
						panic(http.ErrAbortHandler)
					}
					json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": object{"ok": true}})
					return
				}
				if r.Method != "GET" || r.URL.Path != taskPath+"/one" || r.URL.RawQuery != "hostStoreId=tasks" {
					t.Error("unexpected request")
				}
				binding := maps.Clone(approval)
				doc := object{"v": 1, "kind": kind, "taskId": "one", "hostExecutionId": "run", "hostStoreId": "tasks",
					"state": "waiting", "taskRev": 2, "runnerReceiptSeq": 9, "cancelRequested": false, "approval": binding,
					"steps": []any{}, "artifacts": []any{}, "originalCreatePresent": true, "agreement": object{"afterExit": "continue"}}
				if reads.Add(1) > 1 {
					switch tc.change {
					case "pause":
						obj(doc["agreement"])["afterExit"] = "pause"
					case "cancelled":
						doc["cancelRequested"] = true
					case "running":
						doc["state"] = "running"
					case "revision":
						doc["taskRev"] = 3
					case "audit":
						binding["approvalId"] = "new"
					case "wire":
						binding["eventId"] = "new"
					case "execution":
						doc["hostExecutionId"] = "other"
					}
				}
				json.NewEncoder(w).Encode(doc)
			})
			m := &mux{clientID: "live", pending: map[string]pendingRequest{}}
			c.mux = m
			frame := object{"type": "waterfall", "agentId": "agent", "eventId": "wire", "event": "approval/request",
				"request": object{"toolName": tool, "reason": "review this write"}}
			switch tc.change {
			case "agent":
				frame["agentId"] = "other"
			case "call":
				obj(frame["request"])["callId"] = "other"
			case "tool":
				obj(frame["request"])["toolName"] = "other"
			case "question":
				frame["event"] = "user-questions/request"
			}
			m.hostEvent(t.Context(), frame)
			view, err := c.Companion(t.Context(), "taskApproval", p)
			if tc.decision == "" {
				if !errors.Is(err, tc.want) || view != nil || replies.Load() != 0 {
					t.Fatal("unrelated task request exposed")
				}
				return
			}
			event, ok := view["event"].(Event)
			if err != nil || !ok || event.EventID == "" || event.EventID == "wire" || event.Reason != "review this write" || replies.Load() != 0 {
				t.Fatal("missing review-only approval", err)
			}
			p["occurrence"], p["decision"] = event.EventID, tc.decision
			switch tc.change {
			case "forged":
				p["occurrence"] = "wire"
			case "recycled":
				m.hostEvent(t.Context(), object{"type": "cancel", "eventId": "wire"})
				m.hostEvent(t.Context(), frame)
			case "reconnected":
				c.mux = &mux{clientID: "new", pending: map[string]pendingRequest{}}
				c.mux.hostEvent(t.Context(), frame)
			}
			_, err = c.Companion(t.Context(), "respondTaskApproval", p)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			var want int32
			if tc.want == nil || tc.change == "lost" {
				want = 1
			}
			if replies.Load() != want {
				t.Fatalf("got %d submissions, want %d", replies.Load(), want)
			}
		})
	}
}
