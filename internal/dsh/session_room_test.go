package dsh

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestWatchCompanionBeforeFollow(t *testing.T) {
	for _, tc := range []struct {
		scenario, id string
		want         error
	}{
		{"bound", pickedRoom, errPhoneRoom},
		{"switched", pickedRoom, errWrongRoom},
		{"paired", pickedRoom, errFullUnavailable},
		{"paired", "cold", errFullUnavailable},
	} {
		t.Run(tc.scenario+"-"+tc.id, func(t *testing.T) {
			c, creates := roomClient(t, tc.scenario)
			c.paired = tc.scenario == "paired"
			if _, err := c.Sessions(t.Context()); err != nil {
				t.Fatal(err)
			}
			err := c.WatchFrom(t.Context(), tc.id, 1, func(e Event) {
				if e.Type != "reset" {
					t.Error("follow data before access check")
				}
			})
			if !errors.Is(err, tc.want) || creates.Load() != 0 {
				t.Fatal("incorrect room decision", err)
			}
		})
	}
}

func TestSessionRoomOpenBeforeList(t *testing.T) {
	for _, tc := range []struct {
		scenario string
		want     error
	}{{"bound", errPhoneRoom}, {"rebound", nil}} {
		t.Run(tc.scenario, func(t *testing.T) {
			c, _ := roomClient(t, tc.scenario)
			_, err := c.Companion(t.Context(), "openRoom", object{"storeId": "home", "sessionId": pickedRoom})
			if !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
			if _, _, err := c.followAddress(t.Context(), pickedRoom); !errors.Is(err, errPhoneRoom) {
				t.Fatal("did not recheck room before follow", err)
			}
		})
	}
}

func TestSessionRoomColdTarget(t *testing.T) {
	var probes int
	c := profileClient(t, func(method string, args object) object {
		if method == "session/list" {
			return alertOK(object{"items": []object{
				{"sessionId": "ordinary", "projections": object{"values": object{"agentPreset": "custom"}}},
				{"sessionId": "diag", "projections": object{"values": object{"agentPreset": "dsh-go-diagnostics"}}},
				{"sessionId": "cold"}, {"sessionId": "old"}, {"sessionId": "untouched"},
				{"sessionId": "room", "projections": object{"values": object{"title": "cold title"}}},
				{"sessionId": "child", "origin": "subagent", "parentSessionId": "room"},
			}})
		}
		if method != "session/projections" {
			t.Fatal("unexpected method", method)
		}
		probes++
		switch obj(args["request"])["sessionId"] {
		case "cold":
			return alertOK(object{"values": object{}})
		case "old":
			return object{"ok": false, "error": object{"code": "rpc/method-not-found"}}
		case "room":
			return alertOK(object{"values": object{"agentPreset": fullCompanionPreset}})
		}
		t.Fatal("probed the wrong session")
		return nil
	})
	c.paired = true
	if _, err := c.Sessions(t.Context()); err != nil || probes != 0 {
		t.Fatal("listing opened a conversation", err)
	}
	for _, id := range []string{"ordinary", "diag", "not-listed", "cold", "old"} {
		if _, _, err := c.followAddress(t.Context(), id); err != nil {
			t.Fatal(id, err)
		}
	}
	if _, _, err := c.followAddress(t.Context(), "child"); !errors.Is(err, errFullUnavailable) || probes != 3 {
		t.Fatal("child bypassed cold parent check", probes, err)
	}
}

func TestWatchCompanionSnapshotBeforeRepair(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	closed := make(chan struct{})
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/remote.mux" {
			t.Error("repaired history before room confirmation")
			return
		}
		defer close(closed)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.CloseNow()
		for _, value := range []object{
			{"type": "ready", "clientId": "c"},
			{"type": "snapshot", "cursor": 9, "records": []object{}, "projections": object{"values": object{"agentPreset": fullCompanionPreset}}},
		} {
			var frame object
			if wsjson.Read(ctx, conn, &frame) != nil ||
				wsjson.Write(ctx, conn, object{"type": "item", "streamId": frame["streamId"], "value": value}) != nil {
				t.Error("mux handshake")
				return
			}
		}
		var closeFrame object
		if wsjson.Read(ctx, conn, &closeFrame) != nil || closeFrame["type"] != "cancel" {
			t.Error("unconfirmed room follow left open")
		}
	})
	c.paired = true
	err := c.WatchFrom(ctx, "room", 1, func(e Event) {
		if e.Type != "reset" {
			t.Error("emitted unconfirmed snapshot")
		}
	})
	if !errors.Is(err, errFullUnavailable) {
		t.Fatal(err)
	}
	select {
	case <-closed:
	case <-ctx.Done():
		t.Fatal("room follow did not stop")
	}
}
