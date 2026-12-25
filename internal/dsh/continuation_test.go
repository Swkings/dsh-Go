package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestContinuationControl(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 7*time.Second)
	defer cancel()
	seedStarted := make(chan struct{})
	seedStopped := make(chan struct{})
	var reads atomic.Int32
	out := make(chan object, 16)
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/session/projections":
			id, args := readCall(t, r)
			if obj(args["request"])["sessionId"] != "s" {
				t.Error("wrong cold session")
			}
			if reads.Add(1) == 1 {
				close(seedStarted)
				select {
				case <-r.Context().Done():
					close(seedStopped)
				case <-ctx.Done():
					t.Error("seed was not retired")
				}
				return
			}
			result := object{"ok": true, "value": object{"asOfSeq": 14, "values": object{continuationKey: 12}}}
			json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": result})
		case "/api/remote.mux":
			ws, err := websocket.Accept(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer ws.CloseNow()
			next := func(endpoint string) string {
				var frame object
				if err := wsjson.Read(ctx, ws, &frame); err != nil || frame["endpoint"] != endpoint {
					t.Error("missing " + endpoint)
					return ""
				}
				return str(frame["streamId"])
			}
			events := next("$events")
			if err = wsjson.Write(ctx, ws, object{"streamId": events, "type": "item", "value": object{"type": "ready", "clientId": "client"}}); err != nil {
				t.Error(err)
				return
			}
			id := next("session/control")
			for {
				select {
				case <-ctx.Done():
					return
				case frame := <-out:
					frame["streamId"] = id
					if err = wsjson.Write(ctx, ws, frame); err != nil {
						t.Error(err)
						return
					}
					if obj(frame["error"])["code"] == "RPC_TIMEOUT" {
						id = next("session/control")
					}
				}
			}
		default:
			t.Error("unexpected request")
		}
	})
	received := make(chan *Continuation, 16)
	panels := make(chan object, 16)
	usage := make(chan map[string]int64, 16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.WatchPanels(ctx, "s", func(offer *Continuation) { received <- offer }, func(view object) { panels <- view }, func(view map[string]int64) { usage <- view })
	}()
	next := func(n int64) *Continuation {
		t.Helper()
		select {
		case offer := <-received:
			got := int64(-1)
			if offer != nil {
				got = offer.Seq
			}
			if got != n {
				t.Fatalf("expected %d, got %d", n, got)
			}
			return offer
		case <-ctx.Done():
			t.Fatalf("never received %d", n)
			return nil
		}
	}
	nextUsage := func() map[string]int64 {
		t.Helper()
		select {
		case v := <-usage:
			return v
		case <-ctx.Done():
			t.Fatal("missing usage projection")
			return nil
		}
	}
	push := func(value object) { out <- object{"type": "item", "value": value} }
	baseline := func(projection object) {
		push(object{"type": "baseline", "value": object{"projections": object{"s": projection}}})
	}
	change := func(seq int, v any) {
		push(object{"type": "projection", "sessionId": "s", "seq": seq, "key": continuationKey, "value": v})
	}
	change(99, 99) // no authority before the baseline
	baseline(object{"asOfSeq": 10, "values": object{continuationKey: 8, "timeline": object{"name": "plan"}, "sessionStats": object{"turns": 1}}})
	next(8)
	if nextUsage()["turns"] != 1 {
		t.Fatal("usage baseline missing")
	}
	if (<-panels)["name"] != "plan" {
		t.Fatal("missing timeline baseline")
	}
	push(object{"type": "projection", "sessionId": "s", "seq": 12, "key": "timeline", "value": object{"name": "new"}})
	push(object{"type": "projection", "sessionId": "s", "seq": 11, "key": "timeline", "value": object{"name": "stale"}})
	push(object{"type": "projection", "sessionId": "s", "seq": 11, "key": "plan", "value": true})
	push(object{"type": "projection", "sessionId": "other", "seq": 20, "key": continuationKey, "value": 20})
	push(object{"type": "projection", "sessionId": "s", "seq": 11, "changes": []any{
		object{"key": "plan", "val": nil}, object{"key": continuationKey, "val": 11},
	}})
	old := next(11)
	if (<-panels)["name"] != "new" {
		t.Fatal("independent timeline cursor")
	}
	change(12, nil)
	next(-1)
	if !errors.Is(old.Continue(ctx), ErrContinuationExpired) {
		t.Fatal("revoked offer still enabled")
	}
	change(11, 11)
	change(12, 12)
	change(13, 13)
	next(13)
	baseline(object{"asOfSeq": 14, "values": object{}})
	next(-1)
	if <-panels != nil {
		t.Fatal("stale timeline reapplied")
	}
	baseline(nil)
	next(-1)
	if nextUsage() != nil || nextUsage() != nil {
		t.Fatal("stale usage survived reset")
	}
	select {
	case <-seedStarted:
	case <-ctx.Done():
		t.Fatal("cold baseline did not read seed")
	}
	push(object{"type": "projection", "sessionId": "s", "seq": 15, "changes": []any{
		object{"key": continuationKey, "val": 15}, object{"key": "sessionStats", "val": object{"turns": 2}},
	}})
	stale := next(15)
	out <- object{"type": "error", "error": object{"code": "RPC_TIMEOUT"}}
	next(-1)
	if nextUsage()["turns"] != 2 || nextUsage() != nil {
		t.Fatal("control retirement did not clear usage")
	}
	if !errors.Is(stale.Continue(ctx), ErrContinuationExpired) {
		t.Fatal("old control still enabled")
	}
	select {
	case <-seedStopped:
	case <-ctx.Done():
		t.Fatal("old seed survived")
	}
	baseline(nil)
	next(-1)
	next(12)
	for n, value := range []any{-1, 1.5, "3", object{"ending": 1}} {
		change(15+n, value)
		next(-1)
	}
	change(19, 19)
	last := next(19)
	out <- object{"type": "error", "error": object{"code": "gateway/forbidden"}}
	next(-1)
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("retry after refusal")
	}
	if !errors.Is(last.Continue(ctx), ErrContinuationExpired) {
		t.Fatal("refusal did not retire action")
	}
}

func TestContinuationRefusal(t *testing.T) {
	for _, code := range []string{"session/agent-busy", "gateway/forbidden", "gateway/bad-request", "session/continuation-unknown"} {
		t.Run(code, func(t *testing.T) {
			var calls atomic.Int32
			c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				id, args := readCall(t, r)
				calls.Add(1)
				req := obj(args["request"])
				parts, ok := req["content"].([]any)
				if r.URL.Path != "/api/session/prompt" || len(req) != 4 || req["sessionId"] != "child" || req["mode"] != "queue" || !ok || len(parts) != 0 || req["requestId"] == id || str(req["requestId"]) == "" {
					t.Error("not an empty queue prompt")
				}
				if code == "session/continuation-unknown" {
					w.WriteHeader(502)
					return
				}
				json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": object{"ok": false, "error": object{"code": code}}})
			})
			c.routes = map[string]subagent{"child": {parent: "parent", mode: "continuable"}}
			offer := Continuation{client: c, sessionID: "child", live: t.Context(), mux: &mux{}}
			err := offer.Continue(t.Context())
			if calls.Load() != 1 {
				t.Fatal("retry switched endpoint or repeated")
			}
			if code == "session/continuation-unknown" {
				if err == nil || err.Error() != code {
					t.Fatal("unconfirmed write marked successful")
				}
			} else if remote, ok := errors.AsType[*RemoteError](err); !ok || remote.Code != code {
				t.Fatal("refusal lost")
			}
		})
	}
}
