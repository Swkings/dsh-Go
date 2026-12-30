package desktop

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type approvalHost struct {
	url      string
	next     chan string
	question chan map[string]any
	results  chan map[string]any
	wait     chan struct{}
}

// Both hosts and every mux generation deliberately reuse ALL wire IDs.
func loopbackApprovalHost(t *testing.T, ctx context.Context, label string) approvalHost {
	t.Helper()
	type dict = map[string]any
	h := approvalHost{next: make(chan string, 4), question: make(chan dict, 1), results: make(chan dict, 8), wait: make(chan struct{}, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: "fixture"})
		http.Redirect(w, r, "/test", 303)
	})
	mux.HandleFunc("POST /api/$events/result", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID      string `json:"rpcId"`
			Payload struct {
				Args dict `json:"args"`
			} `json:"payload"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("invalid response body")
			return
		}
		select {
		case <-h.wait:
			h.results <- body.Payload.Args
			select {
			case <-ctx.Done():
			case <-r.Context().Done():
			}
			return
		default:
			h.results <- body.Payload.Args
		}
		json.NewEncoder(w).Encode(dict{"type": "server-response", "rpcId": body.ID, "result": dict{"ok": true}})
	})
	mux.HandleFunc("GET /api/remote.mux", func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.CloseNow()
		send := func(id any, item dict) {
			if err := wsjson.Write(ctx, conn, dict{"type": "item", "streamId": id, "value": item}); err != nil && ctx.Err() == nil {
				t.Error("failed to publish test frame")
			}
		}
		var events, follow dict
		if wsjson.Read(ctx, conn, &events) != nil || events["endpoint"] != "$events" {
			t.Error("missing event stream")
			return
		}
		stream := events["streamId"]
		send(stream, dict{"type": "ready", "clientId": "client"})
		if wsjson.Read(ctx, conn, &follow) != nil || follow["endpoint"] != "session/follow" {
			t.Error("missing session stream")
			return
		}
		send(follow["streamId"], dict{"type": "snapshot", "cursor": 0, "records": []any{
			dict{"event": dict{"type": "tool/call", "seq": 0, "data": dict{"name": "bash", "callId": "call", "arguments": `{"command":"fixture ` + label + `","description":"test display"}`}}},
		}})
		ask := func() {
			request := dict{"toolName": "bash", "callId": "call", "displayReason": dict{"en": "review", "zh": "核对"}}
			send(stream, dict{"type": "waterfall", "event": "approval/request", "agentId": "session", "eventId": "event", "request": request})
		}
		ask()
		ask()
		for {
			select {
			case question := <-h.question:
				send(stream, dict{"type": "waterfall", "event": "user-questions/request", "eventId": "event", "agentId": "session", "request": question})
			case method := <-h.next:
				switch method {
				case "drop":
					return
				case "cancel":
					send(stream, dict{"type": "cancel", "eventId": "event"})
				case "approval":
					ask()
				}
			case <-ctx.Done():
				return
			}
		}
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	h.url = server.URL + "/?token=loopback"
	return h
}

func TestApprovalHostAndMuxBinding(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	a := loopbackApprovalHost(t, ctx, "A")
	b := loopbackApprovalHost(t, ctx, "B")
	events := make(chan dsh.Event, 64)
	s := New(func(_ string, v any) { events <- v.(dsh.Event) })
	defer s.ServiceShutdown()
	next := func(kind string) dsh.Event {
		t.Helper()
		for {
			select {
			case e := <-events:
				if e.Type == kind {
					return e
				}
				if e.Type == "approval" || e.Type == "question" || e.Type == "resolved" || e.Type == "error" {
					t.Fatal("unexpected event", e.Type)
				}
			case <-ctx.Done():
				t.Fatal("timed out waiting for", kind)
			}
		}
	}
	connect := func(h approvalHost, label string) string {
		t.Helper()
		if _, err := s.Connect(ctx, h.url); err != nil {
			t.Fatal(err)
		}
		if err := s.Watch("session", -1, watchConnection(t, s)); err != nil {
			t.Fatal(err)
		}
		e := next("approval")
		if e.Approval == nil || e.Approval.Command != "fixture "+label || e.Approval.Description != "test display" || e.DisplayReason["zh"] != "核对" {
			t.Fatal("missing or misassociated tool request")
		}
		return e.EventID
	}
	stale := func(handle string) {
		t.Helper()
		if err := s.Respond(ctx, handle, "allowed-once", nil); err == nil || err.Error() != "dsh/request-not-pending" {
			t.Fatal("expired grant accepted", err)
		}
	}
	first := connect(a, "A")
	old := watchConnection(t, s)
	second := connect(b, "B")
	_, current, err := s.chatTarget("session")
	if err != nil {
		t.Fatal(err)
	}
	for _, connection := range []string{old, ""} {
		if err := s.Watch("session", -1, connection); err != errDisconnected {
			t.Fatal("late watch accepted on the replacement Host", err)
		}
		s.Unwatch(connection)
		if _, live, err := s.chatTarget("session"); err != nil || live != current {
			t.Fatal("late call detached the replacement chat")
		}
	}
	stale(first)
	stale("event")
	b.wait <- struct{}{}
	replied := make(chan error, 1)
	go func() { replied <- s.Respond(ctx, second, "rejected", nil) }()
	select {
	case <-b.results:
	case <-ctx.Done():
		t.Fatal("no in-flight reply")
	}
	stale(second)
	b.next <- "drop"
	third := next("approval").EventID
	select {
	case err := <-replied:
		if err == nil {
			t.Fatal("acknowledged lost response")
		}
	case <-ctx.Done():
		t.Fatal("reply outlived old mux")
	}
	stale(second)
	b.next <- "cancel"
	if next("resolved").EventID != third {
		t.Fatal("host cancellation lost local target")
	}
	b.next <- "approval"
	fourth := next("approval").EventID
	stale(third)
	if len(a.results) != 0 || len(b.results) != 0 {
		t.Fatal("stale request reached the wire")
	}
	if err := s.Respond(ctx, fourth, "allowed-once", nil); err != nil {
		t.Fatal(err)
	}
	if next("resolved").EventID != fourth {
		t.Fatal("approval resolution did not match")
	}
	stale(fourth)
	req := <-b.results
	if req["clientId"] != "client" || req["eventId"] != "event" || req["outcome"].(map[string]any)["value"] != "allowed-once" {
		t.Fatal("host did not receive its original approval")
	}
	type object = map[string]any
	b.question <- object{"questions": []any{object{"id": "item", "question": "test?", "options": []any{object{"label": "SQLite"}}}}}
	q := next("question")
	if err := s.Respond(ctx, q.EventID, "allowed-once", nil); err == nil {
		t.Fatal("question treated as approval")
	}
	if err := s.Respond(ctx, q.EventID, "answer", []dsh.Answer{{ID: "item", Selected: []string{"SQLite"}, Custom: "reply"}}); err != nil {
		t.Fatal(err)
	}
	if next("resolved").EventID != q.EventID {
		t.Fatal("question resolution misrouted")
	}
	answers := (<-b.results)["outcome"].(map[string]any)["value"].(map[string]any)["answers"].([]any)
	if len(answers) != 1 || answers[0].(object)["custom"] != "reply" || answers[0].(object)["selected"].([]any)[0] != "SQLite" || len(b.results) != 0 {
		t.Fatal("missing or duplicate reply")
	}
	// This is the original Flutter schedule card fixture. Only the loopback
	// Host observes the simulated decisions; it never creates a schedule.
	raw, err := os.ReadFile("../../app/test/chat/fixtures/schedule_authorization_request.json")
	if err != nil {
		t.Fatal(err)
	}
	var schedule object
	if err := json.Unmarshal(raw, &schedule); err != nil {
		t.Fatal(err)
	}
	intent := object{"id": "media", "question": "test?", "detail": "test scope", "intent": object{"kind": "approval", "approve": "yes", "reject": "no"},
		"options": []any{object{"label": "yes"}, object{"label": "no"}}}
	for _, request := range []object{schedule, {"questions": []any{intent}}} {
		b.question <- request
		prompt := next("question")
		stale(q.EventID)
		if want, _ := request["purpose"].(string); prompt.Purpose != want {
			t.Fatal("incorrect decision purpose")
		}
		item := request["questions"].([]any)[0].(object)
		id := item["id"].(string)
		options := item["options"].([]any)
		yes := options[0].(object)["label"].(string)
		no := options[1].(object)["label"].(string)
		for _, invalid := range [][]dsh.Answer{
			nil,
			{{ID: id, Custom: yes}},
			{{ID: id, Selected: []string{yes}, Custom: "only if"}},
			{{ID: id, Selected: []string{no, yes}}},
			{{ID: id, Selected: []string{"unlisted"}}},
			{{ID: "other", Selected: []string{yes}}},
		} {
			if err := s.Respond(ctx, prompt.EventID, "answer", invalid); err == nil || err.Error() != "dsh/invalid-decision" {
				t.Fatal("invalid permission answer", err)
			}
		}
		if len(b.results) != 0 {
			t.Fatal("invalid answer reached the Host")
		}
		if err := s.Respond(ctx, prompt.EventID, "answer", []dsh.Answer{{ID: id, Selected: []string{no}}}); err != nil {
			t.Fatal(err)
		}
		if next("resolved").EventID != prompt.EventID {
			t.Fatal("lost permission question")
		}
		choice := (<-b.results)["outcome"].(object)["value"].(object)["answers"].([]any)[0].(object)
		if choice["id"] != id || choice["selected"].([]any)[0] != no || choice["custom"] != nil {
			t.Fatal("changed permission decision")
		}
	}
	b.question <- schedule
	decline := next("question")
	if err := s.Respond(ctx, decline.EventID, "decline", nil); err != nil {
		t.Fatal(err)
	}
	if next("resolved").EventID != decline.EventID {
		t.Fatal("decline lost its pending question")
	}
	outcome := (<-b.results)["outcome"].(object)
	rejection := outcome["error"].(object)
	if outcome["kind"] != "rejected" || rejection["name"] != "UserQuestionError" || rejection["code"] != "ASK_CANCELLED" {
		t.Fatal("Host cannot distinguish an explicit decline from a missing answerer")
	}
}
