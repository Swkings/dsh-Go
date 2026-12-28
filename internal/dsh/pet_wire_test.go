package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// An approval may arrive before the replayed tool call. Only the same
// generation's complete, unfinished call unlocks the native buttons.
func TestPetWire(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	const args = `{"command":"pwd","cwd":"/work"}`
	for _, decision := range []string{"allowed-once", "rejected", "answer"} {
		t.Run(decision, func(t *testing.T) {
			var replies atomic.Int32
			receivedCancel := make(chan bool, 1)
			var c *Client
			c = fixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/$events/result" {
					replies.Add(1)
					id, body := readCall(t, r)
					expected := object{"kind": "result", "value": decision}
					if decision == "answer" {
						expected["value"] = object{"answers": []any{object{"id": "question-1", "selected": []any{"千岛湖"}}}}
					}
					if body["clientId"] != "host" || body["eventId"] != "wire" || !reflect.DeepEqual(body["outcome"], expected) {
						t.Error("wrong host, wire id, or decision payload")
					}
					if got := c.PetPending("s"); got == nil || got.Kind != "open" || got.Text != "" {
						t.Error("offered another answer while busy")
					}
					json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": object{"ok": true}})
					return
				}
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					t.Error(err)
					return
				}
				defer conn.CloseNow()
				read := func() object {
					var frame object
					if wsjson.Read(ctx, conn, &frame) != nil {
						t.Error("socket read")
					}
					return frame
				}
				send := func(id any, value object) {
					if wsjson.Write(ctx, conn, object{"type": "item", "streamId": id, "value": value}) != nil {
						t.Error("socket write")
					}
				}
				events := read()["streamId"]
				send(events, object{"type": "ready", "clientId": "host"})
				follow := read()["streamId"]
				if decision == "answer" {
					send(events, petPrompt("user-questions", object{"questions": []any{petQuestion()}}))
				} else {
					send(events, petPrompt("approval", object{"toolName": "bash", "callId": "cmd"}))
					send(follow, object{"type": "snapshot", "cursor": 1, "records": []any{object{"event": object{"seq": 1, "type": "tool/call", "data": object{"name": "bash", "callId": "cmd", "arguments": args}}}}})
				}
				cancel := read()
				receivedCancel <- cancel["type"] == "cancel" && cancel["streamId"] == follow
			})
			watch, stop := context.WithCancel(ctx)
			defer stop()
			var handle string
			resolved := false
			err := c.Watch(watch, "s", func(e Event) {
				switch e.Type {
				case "resolved":
					resolved = e.EventID == handle
					stop()
				case "approval", "question":
					prompt := c.PetPending("s")
					if prompt == nil || prompt.EventID != e.EventID || prompt.EventID == "wire" {
						t.Error("missing current prompt")
						stop()
						return
					}
					if handle != "" && handle != prompt.EventID {
						t.Error("approval handle changed during snapshot")
					}
					handle = prompt.EventID
					if e.Type == "approval" && e.Approval == nil {
						if prompt.Kind != "open" || prompt.Text != "" {
							t.Error("unknown call was actionable")
						}
						return
					}
					if prompt.Kind != e.Type || e.Type == "approval" && prompt.Text != "bash "+args {
						t.Error("wrong native action")
						stop()
						return
					}
					if err := c.PetRespond(ctx, "s", handle, "next", 0); err == nil || err.Error() != "dsh/invalid-decision" {
						t.Error("unsupported decision")
					}
					if err := c.PetRespond(ctx, "s", handle, decision, 1); err != nil {
						t.Error(err)
						stop()
					}
				}
			})
			if !errors.Is(err, context.Canceled) || !resolved || replies.Load() != 1 || c.PetPending("s") != nil {
				t.Fatal("response did not settle", err)
			}
			// Close does not wait for hijacked WebSockets. Let the fixture
			// consume the final cancellation before t.Cleanup closes the client.
			select {
			case ok := <-receivedCancel:
				if !ok {
					t.Fatal("wrong subscription cancelled")
				}
			case <-ctx.Done():
				t.Fatal("missing stream cancellation")
			}
			if !errors.Is(c.PetRespond(ctx, "s", handle, decision, 1), errNotPending) {
				t.Fatal("repeated response accepted")
			}
		})
	}
}

func TestPetWithdrawDuringReply(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	entered := make(chan struct{})
	var calls atomic.Int32
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		id, _ := readCall(t, r)
		if calls.Add(1) == 1 {
			close(entered)
			select {
			case <-r.Context().Done():
			case <-ctx.Done():
				t.Error("withdrawal did not stop pending reply")
			}
			return
		}
		json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": object{"ok": true}})
	})
	m := &mux{clientID: "active", pending: map[string]pendingRequest{}}
	c.mux = m
	request := petPrompt("user-questions", object{"questions": []any{petQuestion()}})
	m.hostEvent(ctx, request)
	old := c.PetPending("s").EventID
	done := make(chan error, 1)
	go func() { done <- c.PetRespond(ctx, "s", old, "answer", 0) }()
	select {
	case <-ctx.Done():
		t.Fatal("no reply posted")
	case <-entered:
	}
	if err := c.PetRespond(ctx, "s", old, "answer", 1); !errors.Is(err, errNotPending) {
		t.Fatal("parallel reply accepted")
	}
	m.hostEvent(ctx, object{"type": "cancel", "eventId": "wire"})
	m.hostEvent(ctx, request)
	if err := <-done; err == nil {
		t.Fatal("withdrawn reply succeeded")
	}
	next := c.PetPending("s")
	if next == nil || next.EventID == old || next.Kind != "question" {
		t.Fatal("old reply affected replacement prompt")
	}
	if err := c.PetRespond(ctx, "s", next.EventID, "answer", 1); err != nil || calls.Load() != 2 {
		t.Fatal("replacement could not be answered", err)
	}
}
