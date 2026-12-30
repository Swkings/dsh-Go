package dsh

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestChatActivityRoots(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := startAlerts(t, func(method string, args object) object {
			switch method {
			case "session/list":
				return alertOK(object{"items": []object{
					{"sessionId": "a", "running": true, "updatedAt": 123},
					{"sessionId": "b", "running": false, "updatedAt": 55},
					{"sessionId": "side", "running": true, "origin": "side"},
					{"sessionId": "child", "running": true, "origin": "subagent", "parentSessionId": "a"},
					{"sessionId": "orphan", "running": true, "origin": "subagent"},
					{"sessionId": "parented", "running": true, "parentSessionId": "b"},
					{"sessionId": "projected", "running": true, "projections": object{"values": object{"subagent": object{}}}},
					{"sessionId": "room", "running": true, "projections": object{"values": object{"agentPreset": fullCompanionPreset}}},
					{"sessionId": "diagnostic", "running": true, "projections": object{"values": object{"agentPreset": "dsh-go-diagnostics"}}},
				}})
			case "session/projections":
				return alertOK(object{"asOfSeq": 12})
			case "session/page":
				return alertPage(12, "completed", "")
			}
			t.Error("unexpected RPC")
			return nil
		}, false, (*Client).WatchChatActivity)
		f.expect(ChatAlert{Kind: "running", SessionID: "a", Since: 123})
		for _, id := range []string{"a", "room", "diagnostic", "side", "child", "orphan", "parented", "projected"} {
			f.edge("status", id, true)
		}
		f.edge("status", "b", true)
		f.edge("status", "b", true)
		f.expect(ChatAlert{Kind: "running", SessionID: "b"})
		f.edge("status", "a", false)
		f.edge("status", "a", false)
		f.expect(ChatAlert{Kind: "idle", SessionID: "a"}, ChatAlert{Kind: "completed", SessionID: "a", ID: "a@12"})
		f.edge("removed", "b")
		f.edge("status", "b", true)
		f.expect(ChatAlert{Kind: "idle", SessionID: "b"})
		f.edge("added", object{"sessionId": "b", "running": true, "updatedAt": float64(140)})
		f.edge("added", object{"sessionId": "b", "running": true, "updatedAt": float64(142)})
		f.expect(ChatAlert{Kind: "running", SessionID: "b", Since: 140})
		f.edge("added", object{"sessionId": "b", "running": false})
		f.expect(ChatAlert{Kind: "idle", SessionID: "b"})
	})
}

func TestChatActivityLateList(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		f := startAlerts(t, func(method string, args object) object {
			switch method {
			case "session/list":
				<-release
				return alertOK(object{"items": []object{
					{"sessionId": "started", "running": false, "updatedAt": 7},
					{"sessionId": "child", "running": true, "origin": "subagent", "parentSessionId": "started"},
					{"sessionId": "removed", "running": true},
					{"sessionId": "ended", "running": true},
					{"sessionId": "new", "running": false},
				}})
			case "session/projections":
				return alertOK(nil)
			}
			t.Error("unexpected RPC")
			return nil
		}, false, (*Client).WatchChatActivity)
		f.edge("status", "started", true)
		f.edge("status", "child", true)
		f.edge("removed", "removed")
		f.edge("status", "ended", false)
		f.edge("added", object{"sessionId": "new", "running": true, "updatedAt": float64(23)})
		f.expect(ChatAlert{Kind: "running", SessionID: "new", Since: 23})
		close(release)
		f.expect(ChatAlert{Kind: "running", SessionID: "started"})
		f.m.hostEvent(t.Context(), object{"type": "waterfall", "agentId": "child", "eventId": "ask", "event": "approval/request"})
		time.Sleep(attentionDelay)
		request := ChatAlert{Kind: "approval", SessionID: "child", RootID: "started", ID: "ask", Request: f.m.pending["ask"].EventID}
		f.expect(request)
		f.m.hostEvent(t.Context(), object{"type": "cancel", "eventId": "ask"})
		request.Kind, request.RootID = "gone", ""
		f.expect(request)
	})
}

func TestChatActivityReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lists := 0
		release := make(chan struct{})
		f := startAlerts(t, func(method string, args object) object {
			if method != "session/list" {
				t.Error("unexpected RPC")
				return nil
			}
			lists++
			switch lists {
			case 1:
				return alertOK(object{"items": []object{
					{"sessionId": "kept", "running": true, "updatedAt": 33},
					{"sessionId": "removed", "running": true},
				}})
			case 2:
				return alertOK(object{"items": []object{{"sessionId": "kept", "running": true, "updatedAt": 33}}})
			case 3:
				<-release
				return nil
			default:
				return alertOK(object{"items": []object{{"sessionId": "fresh", "running": true}}})
			}
		}, false, (*Client).WatchChatActivity)
		running := ChatAlert{Kind: "running", SessionID: "kept", Since: 33}
		f.expect(running, ChatAlert{Kind: "running", SessionID: "removed"})
		f.reconnect()
		f.expect(running)
		f.reconnect()
		f.edge("status", "kept", true)
		f.expect()
		close(release)
		f.expect()
		f.edge("status", "fresh", true)
		f.expect(ChatAlert{Kind: "running", SessionID: "fresh"})
		f.edge("status", "kept", true)
		f.edge("status", "fresh", true)
		f.expect()
		if lists != 4 {
			t.Fatal("unresolved starts repeatedly read the session list")
		}
	})
}

func TestChatActivityLookupScope(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lists := 0
		f := startAlerts(t, func(method string, args object) object {
			if method != "session/list" {
				t.Error("ancestry lookup probed an unrelated turn")
				return nil
			}
			lists++
			if lists == 1 {
				return alertOK(object{"items": []object{{"sessionId": "old", "running": true}}})
			}
			return alertOK(object{"items": []object{
				{"sessionId": "previous", "running": false},
				{"sessionId": "old", "running": false},
				{"sessionId": "new", "running": true, "origin": "subagent", "parentSessionId": "old"},
			}})
		}, false, (*Client).WatchChatActivity)
		f.expect(ChatAlert{Kind: "running", SessionID: "old"})
		f.edge("status", "new", true)
		f.expect()
		f.edge("status", "new", true)
		f.expect()
		if lists != 2 {
			t.Fatal("expected one ancestry lookup")
		}
	})
}
