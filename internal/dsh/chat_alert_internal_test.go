package dsh

import (
	"testing"
	"testing/synctest"
	"time"
)

// notify_state.dart suppresses a companion reply, never a real request.
func TestChatAlertsInternalSessions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newAlerts(t, func(method string, args object) object {
			req := obj(args["request"])
			switch method {
			case "session/list":
				return alertOK(object{"items": []object{
					{"sessionId": "room", "running": true},
					{"sessionId": "analysis", "running": true},
					{"sessionId": "ordinary", "running": true},
				}})
			case "session/projections":
				preset := map[string]string{"room": fullCompanionPreset, "analysis": "dsh-go-diagnostics", "ordinary": "custom"}[str(req["sessionId"])]
				return alertOK(object{"asOfSeq": 10, "values": object{"agentPreset": preset}})
			case "session/page":
				if obj(req["address"])["sessionId"] != "ordinary" {
					t.Error("internal room history was read")
				}
				return alertPage(10, "completed", "")
			}
			t.Error("unexpected RPC")
			return nil
		}, false)
		f.edge("status", "room", false)
		f.edge("status", "analysis", false)
		f.edge("status", "ordinary", false)
		f.expect(ChatAlert{Kind: "completed", SessionID: "ordinary", ID: "ordinary@10"})
		for _, tc := range []struct{ kind, event string }{{"approval", "approval/request"}, {"question", "user-questions/request"}} {
			f.m.hostEvent(t.Context(), object{"type": "waterfall", "agentId": "room", "eventId": "request", "event": tc.event})
			time.Sleep(800 * time.Millisecond)
			a := ChatAlert{Kind: tc.kind, SessionID: "room", ID: "request", Request: f.m.pending["request"].EventID}
			f.expect(a)
			f.m.hostEvent(t.Context(), object{"type": "cancel", "eventId": "request"})
			a.Kind = "gone"
			f.expect(a)
		}
	})
}
