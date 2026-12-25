package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestEngineTeam(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	client, err := Login(ctx, base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	id, err := client.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	verify := func(board *TeamBoard, enabled bool) {
		t.Helper()
		if board == nil || board.Enabled == nil || *board.Enabled != enabled || board.RootID != id {
			t.Fatalf("missing team projection enabled=%v", enabled)
		}
		if enabled && (len(board.Members) == 0 || board.Members[0].ID != id) {
			t.Fatal("missing lead")
		}
	}
	read := func(enabled bool) {
		t.Helper()
		board, err := client.TeamBoard(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		verify(board, enabled)
	}
	read(false)
	updates := make(chan *TeamBoard, 12)
	done := make(chan error, 1)
	watch, stop := context.WithCancel(ctx)
	defer stop()
	go func() { done <- client.WatchTeam(watch, id, func(board *TeamBoard) { updates <- board }) }()
	wait := func(enabled bool) {
		t.Helper()
		for {
			select {
			case board := <-updates:
				if board != nil && board.Enabled != nil && *board.Enabled == enabled {
					verify(board, enabled)
					return
				}
			case err := <-done:
				t.Fatalf("team watch ended early: %v", err)
			case <-ctx.Done():
				t.Fatalf("missing team update enabled=%v", enabled)
			}
		}
	}
	wait(false)
	for _, enabled := range []bool{true, false} {
		if err := client.SetTeamEnabled(ctx, id, enabled); err != nil {
			t.Fatal(err)
		}
		wait(enabled)
		read(enabled)
		if enabled {
			inbox, err := client.TeamInbox(ctx, id)
			if err != nil || len(inbox.Messages) != 0 || len(inbox.Unreadable) != 0 {
				t.Fatal("new lead should have a readable empty inbox", err)
			}
		}
	}
	stop()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestTeamProjection(t *testing.T) {
	c := &Client{}
	state := teamState{root: "root"}
	baseline := func(seq float64, values object) {
		state.apply(object{"type": "baseline", "value": object{"projections": object{
			"root": object{"asOfSeq": seq, "values": values},
		}}})
	}
	baseline(44, object{"agentTeam": object{"members": []any{object{"id": "old", "phase": "failed"}}}})
	team, err := state.board(c)
	if err != nil || team.Enabled != nil || team.Members[0].Phase != "failed" {
		t.Fatal("legacy roster", err)
	}
	if state.apply(object{"sessionId": "root", "seq": 43.0, "key": "agentTeam"}) ||
		state.apply(object{"sessionId": "other", "seq": 52.0, "key": "agentTeam"}) {
		t.Fatal("wrong root or stale frame")
	}
	baseline(4, object{"agentTeam": object{"enabled": false}})
	if !state.apply(object{"sessionId": "root", "seq": 5.0, "changes": []any{
		object{"key": "agentTeam", "val": object{"enabled": true, "tasks": []any{
			object{"id": "gone", "status": "deleted"},
			object{"id": "task", "status": "pending", "blockedBy": []string{"earlier"}, "writeScopeWarnings": []string{"overlap"}},
		}}},
		object{"key": "subagentCatalog", "val": []any{
			object{"id": "external", "mode": "external"}, object{"id": "shot", "mode": "one-shot"},
			object{"id": "child", "mode": "continuable", "name": "reviewer"}, object{"id": "child", "mode": "continuable"},
		}},
	}}) {
		t.Fatal("missing batch")
	}
	team, err = state.board(c)
	if err != nil || team.Seq != 5 || len(team.Members) != 2 || team.Members[1].Name != "reviewer" ||
		len(team.Tasks) != 1 || team.Tasks[0].BlockedBy[0] != "earlier" || team.Tasks[0].Warnings[0] != "overlap" {
		t.Fatal("wrong projection", err)
	}
	if c.address("child")["parentSessionId"] != "root" {
		t.Fatal("member opened without exact parent")
	}
	state.apply(object{"sessionId": "root", "seq": 6.0, "key": "agentTeam", "value": nil})
	if team, err = state.board(c); err != nil || team != nil {
		t.Fatal("projection not cleared", err)
	}
}

func TestTeamRefusedOnce(t *testing.T) {
	for _, example := range []struct{ code, endpoint, want string }{
		{"gateway/invocation-unavailable", "agentTeams/setEnabled", "agentTeams/unavailable"},
		{"gateway/invocation-unavailable", "other", "gateway/invocation-unavailable: refused"},
		{"remote-access/denied", "agentTeams/setEnabled", "remote-access/denied: refused"},
	} {
		var attempts atomic.Int32
		c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			id, args := readCall(t, r)
			if args["agentId"] != "root" || args["enabled"] != true {
				t.Error("toggle address")
			}
			attempts.Add(1)
			json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": object{
				"ok": false, "error": object{"code": example.code, "message": "refused", "details": object{"endpoint": example.endpoint}},
			}})
		})
		err := c.SetTeamEnabled(t.Context(), "root", true)
		if err == nil || err.Error() != example.want || attempts.Load() != 1 {
			t.Fatal("toggle outcome", err)
		}
	}
}

func TestTeamMessage(t *testing.T) {
	message := func(kind string, parts ...string) *TeamMessage {
		var content []any
		for _, text := range parts {
			content = append(content, object{"type": "text", "text": text})
		}
		return teamMessage("child", object{"type": "user/message", "time": 101.0, "data": object{
			"source": object{"kind": kind, "senderSessionId": "root"}, "content": content,
		}})
	}
	if message("user", "not a team message") != nil || message("agent-message", "control") != nil {
		t.Fatal("unrelated content reached team inbox")
	}
	incoming := message("agent-message", "Team message from lead:", "Review this")
	if incoming == nil || incoming.SenderName != "lead" || incoming.Text != "Review this" || incoming.RecipientID != "child" || incoming.SenderID != "root" {
		t.Fatal("missing team message")
	}
	if legacy := message("team-message", "Old"); legacy == nil || legacy.Text != "Old" {
		t.Fatal("missing historical team message")
	}
}
