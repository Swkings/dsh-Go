package dsh

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func watchActivity(t *testing.T, enabled <-chan bool, rpc profileRPC) *alertFixture {
	return startAlerts(t, rpc, false, func(c *Client, ctx context.Context, emit func(ChatAlert)) error {
		return c.WatchChatActivity(ctx, enabled, emit)
	})
}

func TestChatActivityRoots(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := watchActivity(t, nil, func(method string, args object) object {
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
		})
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
		f := watchActivity(t, nil, func(method string, args object) object {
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
		})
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
		f := watchActivity(t, nil, func(method string, args object) object {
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
		})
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
		f := watchActivity(t, nil, func(method string, args object) object {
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
		})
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

func TestChatActivityPreference(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		enabled := make(chan bool, 1)
		enabled <- false
		lists := 0
		f := watchActivity(t, enabled, func(method string, args object) object {
			if method != "session/list" {
				t.Error("unexpected history read")
				return nil
			}
			lists++
			rows := []object{{"sessionId": "known", "running": true, "updatedAt": 55}}
			if lists > 1 {
				rows = append(rows, object{"sessionId": "public", "running": true, "updatedAt": 70},
					object{"sessionId": "child", "running": true, "origin": "subagent", "parentSessionId": "known"},
				)
				if lists == 2 {
					rows = append(rows, object{"sessionId": "unrelated", "running": false})
				}
			}
			return alertOK(object{"items": rows})
		})
		known := ChatAlert{Kind: "running", SessionID: "known", Since: 55}
		public := ChatAlert{Kind: "running", SessionID: "public", Since: 70}
		f.expect(known)
		f.edge("status", "public", true)
		f.edge("status", "child", true)
		f.edge("status", "unknown", true)
		f.expect()
		if lists != 1 {
			t.Fatal("disabled progress fetched extra summaries")
		}
		enabled <- true
		f.expect(public)
		enabled <- true
		f.edge("status", "unknown", true)
		f.expect()
		if lists != 2 {
			t.Fatal("enabling must coalesce unknown running sessions")
		}
		enabled <- false
		f.edge("status", "new", true)
		f.expect()
		f.reconnect()
		f.expect(known, public)
		f.edge("status", "new", true)
		f.expect()
		if lists != 3 {
			t.Fatal("reconnect lost the progress preference")
		}
		enabled <- true
		f.expect()
		if lists != 4 {
			t.Fatal("did not recheck activity after reconnect")
		}
	})
}
