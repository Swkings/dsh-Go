package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func verifyForks(t *testing.T, ctx context.Context, c *Client, source string) {
	t.Helper()
	page := func(id string) Page {
		t.Helper()
		received := errors.New("snapshot")
		var page Page
		err := c.stream(ctx, "session/follow", object{"request": object{"address": c.address(id), "maxMessages": 200}}, nil, "", func(d delivery) error {
			chat := transcript{emit: func(e Event) {
				if e.Type == "snapshot" {
					page.Messages = e.Messages
				}
			}}
			if err := chat.apply(d); err != nil {
				return err
			}
			return received
		})
		if !errors.Is(err, received) {
			t.Fatalf("read fork: %v", err)
		}
		return page
	}
	seed := page(source)
	if len(seed.Messages) == 0 {
		t.Fatal("missing archived assistant message")
	}
	reply := seed.Messages[len(seed.Messages)-1]
	if reply.Role != "assistant" || reply.ForkSeq == nil || *reply.ForkSeq <= reply.Seq {
		t.Fatalf("expected branchable archived reply, role=%s seq=%d", reply.Role, reply.Seq)
	}
	for _, at := range []*int64{nil, reply.ForkSeq} {
		child, err := c.Fork(ctx, source, at)
		if err != nil || child.QueueStateUnknown || child.LeftQueued != 0 || child.TitleFailed {
			t.Fatal("fork failed", err)
		}
		forked := page(child.SessionID)
		if len(forked.Messages) != len(seed.Messages) || forked.Messages[len(forked.Messages)-1].Text != reply.Text {
			t.Fatal("missing branch history")
		}
	}
	if rows, err := c.Sessions(ctx); err != nil || len(rows) != 3 {
		t.Fatal("expected original and two forks", err)
	}
	if _, err := c.ForkBeforePrompt(ctx, source, seed.Messages[0].Seq); !errors.Is(err, errPromptCut) {
		t.Fatal("imported first prompt has no previous history")
	}
	prompt := seed.Messages[len(seed.Messages)-2]
	if prompt.Role != "user" {
		t.Fatal("missing archived prompt")
	}
	child, err := c.ForkBeforePrompt(ctx, source, prompt.Seq)
	if err != nil || child.QueueStateUnknown || child.LeftQueued != 0 {
		t.Fatal("fork before prompt failed", err)
	}
	if len(page(child.SessionID).Messages) != len(seed.Messages)-2 || len(page(source).Messages) != len(seed.Messages) {
		t.Fatal("prompt retained on child or lost from original")
	}
}

func TestFork(t *testing.T) {
	mutations := make(chan string, 8)
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		id, args := readCall(t, r)
		request := obj(args["request"])
		method := strings.TrimPrefix(r.URL.Path, "/api/")
		result := object{"ok": true}
		mutations <- method
		if method != "session/fork" && request["sessionId"] != "child" {
			t.Error("mutation targeted original")
		}
		switch method {
		case "session/fork":
			if request["sessionId"] != "source" || request["atSeq"] != 13.0 {
				t.Error("incorrect cut")
			}
			result["value"] = object{"sessionId": "child"}
		case "session/projections":
			result["value"] = object{"values": object{"title": "标题（9）", "inbox": object{
				"next-step": []object{{"id": "q1"}}, "next-turn": []object{{"id": "gone"}},
			}}}
		case "session/updateQueue":
			if obj(request["action"])["kind"] != "remove" {
				t.Error("wrong action")
			}
			code := "gateway/internal"
			if request["itemId"] == "gone" {
				code = "session/queue-item-not-found"
			}
			result = object{"ok": false, "error": object{"code": code}}
		case "session/rename":
			if request["title"] != "标题（10）" {
				t.Error("wrong title")
			}
		default:
			t.Error("unexpected operation")
		}
		json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": result})
	})
	at := int64(13)
	out, err := c.Fork(t.Context(), "source", &at)
	if err != nil || out.SessionID != "child" || out.QueueStateUnknown || out.LeftQueued != 1 || out.TitleFailed || len(mutations) != 5 {
		t.Fatal("wrong cleanup result", out, err)
	}
}

func TestForkUnconfirmed(t *testing.T) {
	for _, refused := range []bool{false, true} {
		c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			id, args := readCall(t, r)
			if _, ok := obj(args["request"])["atSeq"]; ok {
				t.Error("latest must omit atSeq")
			}
			result := object{"ok": false, "error": object{"code": "session/fork-unavailable"}}
			if !refused && r.URL.Path == "/api/session/fork" {
				result = object{"ok": true, "value": object{"sessionId": "child"}}
			}
			json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": result})
		})
		out, err := c.Fork(t.Context(), "source", nil)
		if (err != nil) != refused || out.QueueStateUnknown == refused {
			t.Fatal("created fork confused with refusal", err)
		}
	}
}

func TestForkPoints(t *testing.T) {
	for _, example := range []struct {
		next, end string
		valid     bool
	}{
		{"step/end", "completed", true}, {"step/end", "aborted", true}, {"step/end", "error", false},
		{"tool/call", "completed", false}, {"tool/result", "completed", false}, {"llm/retry", "completed", false},
		{"assistant/message", "completed", false}, {"turn/start", "completed", false},
	} {
		rows := []any{
			object{"event": object{"seq": 12.0, "type": "assistant/message", "data": object{"turn": 1.0, "message": object{"content": []any{object{"type": "text", "text": "answer"}}}}}},
			object{"event": object{"seq": 13.0, "type": example.next}},
			object{"event": object{"seq": 14.0, "type": "turn/end", "data": object{"turn": 1.0, "reason": object{"kind": example.end}}}},
		}
		state := transcript{}
		page, _, err := state.readPage(object{"records": rows}, 14)
		if err != nil || (page.Messages[0].ForkSeq != nil) != example.valid {
			t.Fatal("wrong cut", example, err)
		}
		var completed *Message
		stream := transcript{emit: func(e Event) {
			if e.Type == "status" {
				completed = e.Message
			}
		}}
		if err := stream.apply(delivery{item: object{"type": "snapshot", "cursor": 12.0, "records": rows[:1]}}); err != nil {
			t.Fatal(err)
		}
		for _, row := range rows[1:] {
			if err := stream.apply(delivery{item: object{"type": "event", "event": obj(row)["event"]}}); err != nil {
				t.Fatal(err)
			}
		}
		if (completed != nil) != example.valid || completed != nil && *completed.ForkSeq != 14 {
			t.Fatal("live branch diverged", example)
		}
	}
}
