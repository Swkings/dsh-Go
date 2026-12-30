package desktop

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/mobile"
	"github.com/Swkings/dsh-Go/internal/testengine"
	"github.com/google/uuid"
)

func TestPetAskEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	events := make(chan dsh.Event, 64)
	s := New(func(topic string, value any) {
		if topic == "chat" {
			select {
			case events <- value.(dsh.Event):
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal(err)
	}
	id, err := s.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Watch(id, -1, watchConnection(t, s)); err != nil {
		t.Fatal(err)
	}
	wait := func(kind string) dsh.Event {
		t.Helper()
		for {
			select {
			case e := <-events:
				if e.Type == kind && e.SessionID == id {
					return e
				}
			case <-ctx.Done():
				t.Fatal("missing event", kind)
			}
		}
	}
	scope := wait("snapshot").Scope
	offer := s.petAsk(ctx, mobile.PetAskRequest{Action: "current"})
	if offer.Issue != "" || offer.New || offer.Offer == "" || offer.Host == "" || strings.Contains(offer.Host, token) || offer.Title == "" {
		t.Fatal("missing or unsafe target")
	}
	send := mobile.PetAskRequest{Action: "send", Offer: offer.Offer, Text: "  hello  "}
	sent := s.petAsk(ctx, send)
	if sent.Issue != "" || sent.Preview == "" {
		t.Fatal("missing receipt", sent.Issue)
	}
	s.mu.Lock()
	p := s.petAsks.preview
	s.mu.Unlock()
	if p == nil || p.key != sent.Preview || p.id != id || uuid.Validate(p.requestID) != nil {
		t.Fatal("wrong preview target")
	}
	if m := wait("append").Message; m == nil || m.Role != "user" || m.Text != "hello" || m.RequestID != p.requestID {
		t.Fatal("missing user prompt receipt")
	}
	if r := s.petAsk(ctx, send); r.Issue != "stale" {
		t.Fatal("duplicated send")
	}
	fresh := s.petAsk(ctx, mobile.PetAskRequest{Action: "new"})
	if s.petAsk(ctx, mobile.PetAskRequest{Action: "preview", Offer: sent.Preview}).Issue != "stale" {
		t.Fatal("retired receipt accepted")
	}
	if !fresh.New || fresh.Offer == "" || fresh.Host != offer.Host {
		t.Fatal("new chat not offered")
	}
	if r := s.petAsk(ctx, mobile.PetAskRequest{Action: "send", Offer: fresh.Offer, Text: "other"}); r.Issue != "" {
		t.Fatal(r.Issue)
	}
	if _, target, err := s.chatTarget(id); err != nil || target.key != scope {
		t.Fatal("pet replaced foreground chat")
	}
	if rows, err := s.Sessions(ctx); err != nil || len(rows) != 2 {
		t.Fatal("expected two chats", err)
	}
}

func TestPetAskRevalidate(t *testing.T) {
	ctx := t.Context()
	var running, child atomic.Bool
	s, st := commandHost(t, func(_ context.Context, method string, _ commandObject) commandObject {
		if method != "session/list" {
			t.Error("unauthorized request", method)
			return nil
		}
		row := commandObject{"sessionId": "main", "agentAvailable": true, "running": running.Load(), "projections": commandObject{"values": commandObject{"title": "private"}}}
		if child.Load() {
			row["origin"] = "subagent"
		}
		return commandObject{"ok": true, "value": commandObject{"items": []commandObject{row}}}
	})
	current := func() mobile.PetAskReply { return s.petAsk(ctx, mobile.PetAskRequest{Action: "current"}) }
	send := func(o mobile.PetAskReply) string {
		return s.petAsk(ctx, mobile.PetAskRequest{Action: "send", Offer: o.Offer, Text: "hello"}).Issue
	}
	first := current()
	if first.New || first.Issue != "" || strings.Contains(first.Title, "private") {
		t.Fatal("target")
	}
	running.Store(true)
	if send(first) != "busy" || !current().New {
		t.Fatal("host progress ignored")
	}
	running.Store(false)
	next := current()
	st.chat.running.Store(true)
	if send(next) != "busy" {
		t.Fatal("live status ignored")
	}
	st.chat.running.Store(false)
	s.updateChatScope(st, "main", "snapshot")
	if send(next) != "stale" {
		t.Fatal("reused old watch")
	}
	child.Store(true)
	if !current().New {
		t.Fatal("subagent selected")
	}
	child.Store(false)
	next = current()
	s.petAsk(ctx, mobile.PetAskRequest{Action: "close", Offer: first.Offer})
	running.Store(true)
	if send(next) != "busy" {
		t.Fatal("old close revoked new offer")
	}
	s.petAsk(ctx, mobile.PetAskRequest{Action: "close", Offer: next.Offer})
	if send(next) != "stale" {
		t.Fatal("closed offer reused")
	}
	s.Disconnect()
	if current().Issue != "offline" {
		t.Fatal("no active host")
	}
}

func TestPetAskNewChatRetry(t *testing.T) {
	ctx := t.Context()
	var creates, reads atomic.Int32
	requests := make(chan string, 4)
	s, _ := commandHost(t, func(_ context.Context, method string, args commandObject) commandObject {
		ok := func(v any) commandObject { return commandObject{"ok": true, "value": v} }
		switch method {
		case "agentPresets/list":
			return ok(commandObject{})
		case "session/create":
			creates.Add(1)
			return ok(commandObject{"sessionId": "created"})
		case "session/list":
			if reads.Add(1) == 1 {
				return ok(commandObject{"items": []commandObject{}})
			}
			return ok(commandObject{"items": []commandObject{{"sessionId": "created", "agentAvailable": true, "running": false}}})
		case "session/prompt":
			req := args["request"].(commandObject)
			if req["sessionId"] != "created" || req["mode"] != "queue" {
				t.Error("wrong prompt target")
			}
			requests <- req["requestId"].(string)
			if len(requests) < 3 {
				return commandObject{"ok": false, "error": commandObject{"code": "private", "message": "private"}}
			}
			return ok(nil)
		}
		t.Error("unexpected", method)
		return nil
	})
	offer := s.petAsk(ctx, mobile.PetAskRequest{Action: "new"})
	send := func(text string) mobile.PetAskReply {
		return s.petAsk(ctx, mobile.PetAskRequest{Action: "send", Offer: offer.Offer, Text: text})
	}
	if send(" ").Issue != "invalid" || send(strings.Repeat("鲸🐋", 1334)).Issue != "invalid" || creates.Load() != 0 {
		t.Fatal("invalid draft created a session")
	}
	for i := 0; i <= 2; i++ {
		r := send("hello")
		if r.Issue != "failed" || r.New || r.Offer != offer.Offer || r.Title == "" || creates.Load() != 1 || len(requests) != i {
			t.Fatal("unrequested retry or lost session", r.Issue)
		}
	}
	if r := send("edited"); r.Issue != "" || len(requests) != 3 || creates.Load() != 1 {
		t.Fatal("edited retry failed")
	}
	a, b, c := <-requests, <-requests, <-requests
	if a == "" || a != b || a == c {
		t.Fatal("receipt identity did not follow draft")
	}
}

func TestPetAskRevokeDuringRead(t *testing.T) {
	for _, action := range []string{"close", "switch", "reset"} {
		t.Run(action, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			blocked, done := make(chan struct{}), make(chan struct{})
			var first atomic.Bool
			s, st := commandHost(t, func(call context.Context, method string, _ commandObject) commandObject {
				if method != "session/list" {
					t.Error("stale action reached host", method)
					return nil
				}
				if !first.Swap(true) {
					return commandObject{"ok": true, "value": commandObject{"items": []commandObject{{"sessionId": "main", "agentAvailable": true, "running": false}}}}
				}
				close(blocked)
				select {
				case <-call.Done():
					close(done)
				case <-ctx.Done():
				}
				return nil
			})
			offer := s.petAsk(ctx, mobile.PetAskRequest{Action: "current"})
			request := mobile.PetAskRequest{Action: "send", Offer: offer.Offer, Text: "ask"}
			result := make(chan mobile.PetAskReply, 1)
			go func() { result <- s.petAsk(ctx, request) }()
			select {
			case <-blocked:
			case <-ctx.Done():
				t.Fatal("no verification read")
			}
			if s.petAsk(ctx, request).Issue != "busy" {
				t.Fatal("duplicate request accepted")
			}
			switch action {
			case "close":
				s.petAsk(ctx, mobile.PetAskRequest{Action: "close", Offer: offer.Offer})
			case "switch":
				promptHost(t, s, func(http.ResponseWriter, *http.Request) { t.Error("request reached replacement host") })
			case "reset":
				s.updateChatScope(st, "main", "snapshot")
			}
			select {
			case <-done:
			case <-ctx.Done():
				t.Fatal("request not cancelled")
			}
			select {
			case r := <-result:
				if r.Issue != "stale" {
					t.Fatal(r.Issue)
				}
			case <-ctx.Done():
				t.Fatal("request did not return")
			}
			if s.petAsk(ctx, request).Issue != "stale" {
				t.Fatal("revoked offer accepted")
			}
		})
	}
}
