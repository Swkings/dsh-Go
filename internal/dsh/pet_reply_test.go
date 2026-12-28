package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// Derive the lookup key from the captured queue insertion. DSH carries it
// into the durable user receipt, but not into the assistant message.
func capturedPetReply(t *testing.T, name string) (frames []object, id, requestID, answer string) {
	t.Helper()
	file, err := os.Open("../../packages/dsh_client/test/fixtures/follow_" + name + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var receipt string
	decoder := json.NewDecoder(file)
	for decoder.More() {
		var item object
		if decoder.Decode(&item) != nil {
			t.Fatal("invalid captured frame")
		}
		frames = append(frames, item)
		event := obj(item["event"])
		data := obj(event["data"])
		switch event["type"] {
		case "agent/inbox/spliced":
			for _, entry := range list(data["inserted"]) {
				requestID = str(obj(obj(entry)["source"])["rpcId"])
			}
		case "user/message":
			if ownForkPrompt(event) {
				receipt = str(obj(data["source"])["rpcId"])
			}
		case "assistant/message":
			for _, part := range list(obj(data["message"])["content"]) {
				if obj(part)["type"] == "text" {
					answer = str(obj(part)["text"])
				}
			}
		}
	}
	if requestID == "" || receipt != requestID || answer == "" {
		t.Fatal("capture lacks an inbox-to-user rpcId match or final text")
	}
	return frames, str(obj(frames[0]["header"])["id"]), requestID, answer
}

func TestPetReplyFollow(t *testing.T) {
	for _, scenario := range []string{"live", "snapshot", "reconnect", "restart", "running", "cancel", "aborted", "unrelated"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			name := "reply_ok"
			if scenario == "live" {
				name = "approval_with_resync"
			} else if scenario == "aborted" {
				name = "cancel"
			}
			frames, id, request, want := capturedPetReply(t, name)
			ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
			defer cancel()
			var attempts, repairs atomic.Int32
			var records []any
			for _, item := range frames {
				if item["type"] == "event" {
					records = append(records, item)
				}
			}
			client := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/session/page" && scenario == "reconnect" {
					rpc, args := readCall(t, r)
					window := obj(args["request"])
					if window["throughSeq"] != 18. || window["beforeSeq"] != 17. || obj(window["address"])["sessionId"] != id {
						t.Error("repair changed the cursor or session")
					}
					repairs.Add(1)
					page := object{"records": records[6:12]} // seq 11..16
					json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": rpc, "result": object{"ok": true, "value": page}})
					return
				}
				if r.URL.Path != "/api/remote.mux" {
					t.Error("unexpected RPC")
					return
				}
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					t.Error("mux unavailable")
					return
				}
				defer conn.CloseNow()
				send := func(stream any, item object) {
					if wsjson.Write(ctx, conn, object{"type": "item", "streamId": stream, "value": item}) != nil && ctx.Err() == nil {
						t.Error("frame write")
					}
				}
				var events, open, end object
				if wsjson.Read(ctx, conn, &events) != nil || events["endpoint"] != "$events" {
					t.Error("missing event channel")
					return
				}
				send(events["streamId"], object{"type": "ready", "clientId": "host"})
				if wsjson.Read(ctx, conn, &open) != nil || open["endpoint"] != "session/follow" {
					t.Error("missing read-only follow")
					return
				}
				args := obj(obj(open["payload"])["args"])
				if obj(obj(args["request"])["address"])["sessionId"] != id {
					t.Error("wrong session")
				}
				stream := open["streamId"]
				attempt := attempts.Add(1)
				switch scenario {
				case "snapshot":
					send(stream, object{"type": "snapshot", "cursor": 18, "records": records})
				case "restart":
					if attempt == 1 {
						send(stream, object{"type": "snapshot", "cursor": 18, "records": records})
						return
					}
					next := object{"event": object{"seq": 19, "type": "turn/start", "data": object{"turn": 2}}}
					send(stream, object{"type": "snapshot", "cursor": 19, "records": []any{next}})
				case "reconnect":
					if attempt == 1 {
						send(stream, object{"type": "snapshot", "cursor": 10, "records": records[:6]})
						return
					}
					send(stream, object{"type": "snapshot", "cursor": 18, "records": records[12:]})
				default:
					for _, item := range frames {
						send(stream, item)
					}
				}
				if scenario == "running" || scenario == "live" {
					target := id
					if scenario == "live" {
						target = "different"
					}
					send(events["streamId"], object{"type": "emit", "event": "api-session/status", "args": []any{target, true}})
				}
				if scenario == "cancel" || scenario == "unrelated" {
					time.AfterFunc(100*time.Millisecond, cancel)
				}
				if wsjson.Read(t.Context(), conn, &end) == nil && (end["type"] != "cancel" || end["streamId"] != stream) {
					t.Error("observer affected another stream")
				}
			})
			if scenario == "unrelated" {
				request = uuid()
			}
			if scenario == "live" {
				// Pre-bind the foreground chat's approval. A second approval
				// projection for the same call would retire its original handle.
				m, err := client.link(ctx)
				if err != nil {
					t.Fatal("failed to attach foreground chat")
				}
				bound, retire := context.WithCancel(ctx)
				defer retire()
				for _, row := range records {
					event := obj(obj(row)["event"])
					if event["type"] == "tool/call" {
						call := obj(event["data"])
						e := Event{Type: "approval", SessionID: id, EventID: "foreground", ToolName: str(call["name"]), CallID: str(call["callId"])}
						m.mu.Lock()
						m.pending["wire"] = pendingRequest{Event: e, pet: &petApproval{ctx: bound, cancel: retire, handle: e.EventID}}
						m.mu.Unlock()
					}
				}
				defer func() {
					if bound.Err() != nil {
						t.Error("passive follow retired a foreground approval")
					}
				}()
			}
			start := time.Now()
			got, err := client.PetReply(ctx, id, request)
			switch scenario {
			case "cancel", "unrelated":
				if got != "" || !errors.Is(err, context.Canceled) {
					t.Fatal("cancellation leaked an unrelated or unsettled message")
				}
			case "aborted", "running", "restart":
				if got != "" || err != nil {
					t.Fatal("returned a stopped or superseded reply")
				}
			default:
				if err != nil || got != want || time.Since(start) < 1500*time.Millisecond {
					t.Fatal("missing, premature or incorrect reply")
				}
			}
			if scenario == "reconnect" && (attempts.Load() != 2 || repairs.Load() != 1) {
				t.Fatal("missing history not repaired on reconnect")
			}
		})
	}
}

func TestPetReplyOwnership(t *testing.T) {
	start := object{"type": "turn/start", "data": object{"turn": 1.}}
	prompt := func(id string) object {
		return object{"type": "user/message", "data": object{"role": "user", "source": object{"kind": "user", "rpcId": id}}}
	}
	own, foreign, delegated := prompt("own"), prompt("other"), prompt("own")
	obj(obj(delegated["data"])["source"])["principal"] = object{}
	answer := object{"type": "assistant/message", "data": object{"turn": 1., "message": object{"content": []any{
		object{"type": "reasoning", "text": "hidden"}, object{"type": "text", "text": " original "},
	}}}}
	mixed := object{"type": "assistant/message", "data": object{"turn": 1., "message": object{"content": []any{
		object{"type": "text", "text": "partial"}, object{"type": "tool-call"},
	}}}}
	end := func(turn float64, kind string) object {
		return object{"type": "turn/end", "data": object{"turn": turn, "reason": object{"kind": kind}}}
	}
	done := end(1, "completed")
	for name, events := range map[string][]object{
		"no start":          {own, answer, done},
		"delegated":         {start, delegated, answer, done},
		"wrong end":         {start, own, answer, end(2, "completed")},
		"blocked":           {start, own, answer, end(1, "blocked")},
		"extra input":       {start, own, foreign, answer, done},
		"other first":       {start, foreign, own, answer, done},
		"duplicate receipt": {start, own, own, answer, done},
		"new turn":          {start, own, answer, done, start},
		"tool":              {start, own, answer, {"type": "tool/call"}, done},
		"inline tool":       {start, own, mixed, done},
		"retry":             {start, own, answer, {"type": "llm/retry"}, done},
		"allowed":           {start, foreign, answer, done, start, own, answer, end(1, "max-tokens")},
	} {
		t.Run(name, func(t *testing.T) {
			reply := petReplyTurn{seq: -1, requestID: "own"}
			var err error
			for i, event := range events {
				event["seq"] = float64(i)
				if err = reply.observe(event); err != nil {
					break
				}
			}
			if name == "allowed" {
				if err != nil || reply.text != " original " {
					t.Fatal("did not retain only original visible answer")
				}
			} else if !errors.Is(err, errPetReplyAbsent) {
				t.Fatal("accepted ambiguous ownership or non-final text")
			}
		})
	}
}
