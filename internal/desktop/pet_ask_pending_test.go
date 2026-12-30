package desktop

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/mobile"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestPetAskPending(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	events := make(chan dsh.Event, 32)
	s := New(func(_ string, v any) { events <- v.(dsh.Event) })
	defer s.ServiceShutdown()
	type obj = map[string]any
	replace := make(chan struct{})
	approve := make(chan struct{})
	results := make(chan string, 2)
	promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/remote.mux" {
			ws, err := websocket.Accept(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer ws.CloseNow()
			send := func(stream any, v obj) {
				if err := wsjson.Write(ctx, ws, obj{"type": "item", "streamId": stream, "value": v}); err != nil && ctx.Err() == nil {
					t.Error(err)
				}
			}
			var host, follow obj
			if wsjson.Read(ctx, ws, &host) != nil || host["endpoint"] != "$events" {
				t.Error("missing host stream")
				return
			}
			stream := host["streamId"]
			send(stream, obj{"type": "ready", "clientId": "client"})
			if wsjson.Read(ctx, ws, &follow) != nil || follow["endpoint"] != "session/follow" {
				t.Error("missing watch")
				return
			}
			call := obj{"name": "bash", "callId": "check", "arguments": `{"command":"pwd","cwd":"/tmp"}`}
			send(follow["streamId"], obj{"type": "snapshot", "cursor": 0, "records": []obj{
				{"event": obj{"type": "tool/call", "seq": 0, "data": call}},
			}})
			question := obj{"id": "q", "question": "choose", "multiSelect": false, "options": []obj{{"label": "one"}, {"label": "two"}}}
			ask := obj{"type": "waterfall", "event": "user-questions/request", "agentId": "main", "eventId": "same", "request": obj{"questions": []obj{question}}}
			send(stream, ask)
			select {
			case <-replace:
			case <-ctx.Done():
				return
			}
			// The same wire ID can describe an entirely new occurrence.
			send(stream, obj{"type": "cancel", "eventId": "same"})
			send(stream, ask)
			select {
			case <-approve:
				send(stream, obj{"type": "waterfall", "event": "approval/request", "agentId": "main", "eventId": "same",
					"request": obj{"toolName": "bash", "callId": "check"}})
			case <-ctx.Done():
				return
			}
			<-ctx.Done()
			return
		}
		var req struct {
			RPCID   string
			Payload struct{ Args obj }
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("invalid RPC")
			return
		}
		result := obj{"ok": true}
		switch r.URL.Path {
		case "/api/session/list":
			result["value"] = obj{"items": []obj{{"sessionId": "main", "running": true, "agentAvailable": true}}}
		case "/api/$events/result":
			args := req.Payload.Args
			data, _ := json.Marshal(args["outcome"])
			if args["eventId"] != "same" || args["clientId"] != "client" {
				t.Error("wrong target")
			}
			results <- string(data)
		default:
			t.Error("unexpected RPC", r.URL.Path)
		}
		json.NewEncoder(w).Encode(obj{"type": "server-response", "rpcId": req.RPCID, "result": result})
	})
	if err := s.Watch("main", -1, watchConnection(t, s)); err != nil {
		t.Fatal(err)
	}
	wait := func(kind string) dsh.Event {
		t.Helper()
		for {
			select {
			case e := <-events:
				if e.Type == kind {
					return e
				}
			case <-ctx.Done():
				t.Fatal("timeout waiting for", kind)
			}
		}
	}
	next := func() mobile.PetAskReply {
		t.Helper()
		e := wait("question")
		o := s.petAsk(ctx, mobile.PetAskRequest{Action: "current"})
		if o.Issue != "" || o.New || o.Pending == nil || o.Pending.EventID != e.EventID ||
			o.Pending.Kind != "question" || !slices.Equal(o.Pending.Choices, []string{"one", "two"}) {
			t.Fatal("missing question")
		}
		return o
	}
	o := next()
	if r := s.petAsk(ctx, mobile.PetAskRequest{Action: "send", Offer: o.Offer, Text: "bypass"}); r.Issue != "busy" || r.Pending == nil {
		t.Fatal("sent while awaiting a response")
	}
	close(replace)
	wait("resolved")
	req := mobile.PetAskRequest{Action: "respond", Offer: o.Offer, EventID: o.Pending.EventID, Decision: "answer", Index: 1}
	if r := s.petAsk(ctx, req); r.Issue != "stale" {
		t.Fatal("answered a withdrawn question", r.Issue)
	}
	o = next()
	req.Offer, req.EventID, req.Index = o.Offer, o.Pending.EventID, 2
	if r := s.petAsk(ctx, req); r.Issue != "invalid" || r.Pending == nil {
		t.Fatal("out of range selection")
	}
	req.Index = 1
	if r := s.petAsk(ctx, req); r.Issue != "" {
		t.Fatal(r.Issue)
	}
	if r := s.petAsk(ctx, req); r.Issue != "stale" {
		t.Fatal("duplicate answer")
	}
	if len(results) != 1 || <-results != `{"kind":"result","value":{"answers":[{"id":"q","selected":["two"]}]}}` {
		t.Fatal("wrong answer")
	}
	close(approve)
	e := wait("approval")
	o = s.petAsk(ctx, mobile.PetAskRequest{Action: "current"})
	if o.Pending == nil || o.Pending.EventID != e.EventID || o.Pending.Kind != "approval" || o.Pending.Text != `bash {"command":"pwd","cwd":"/tmp"}` {
		t.Fatal("missing complete approval")
	}
	req = mobile.PetAskRequest{Action: "respond", Offer: o.Offer, EventID: e.EventID, Decision: "next"}
	if r := s.petAsk(ctx, req); r.Issue != "invalid" {
		t.Fatal("unsafe decision")
	}
	req.Decision = "allowed-once"
	if r := s.petAsk(ctx, req); r.Issue != "" || len(results) != 1 || <-results != `{"kind":"result","value":"allowed-once"}` {
		t.Fatal("missing one-time approval", r.Issue)
	}
}
