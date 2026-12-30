package desktop

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// The prompt RPC is outstanding while the user changes screens or Hosts.
// An explicit refusal has no session/status or turn/end to announce it.
func TestChatAlertSendRefused(t *testing.T) {
	type obj = commandObject
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	s := New(nil)
	defer s.ServiceShutdown()
	listed := make(chan struct{}, 1)
	waiting, release := make(chan struct{}, 1), make(chan struct{}, 1)
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/remote.mux" {
			ws, err := websocket.Accept(w, r, nil)
			if err != nil {
				t.Error("mux upgrade failed")
				return
			}
			defer ws.CloseNow()
			var open obj
			if wsjson.Read(ctx, ws, &open) != nil || open["endpoint"] != "$events" ||
				wsjson.Write(ctx, ws, obj{"streamId": open["streamId"], "type": "item", "value": obj{"type": "ready", "clientId": "c"}}) != nil {
				t.Error("mux handshake failed")
				return
			}
			_, _, _ = ws.Read(ctx)
			return
		}
		var rpc struct {
			RPCID   string
			Method  string
			Payload struct {
				Args struct{ Request struct{ RequestID string } }
			}
		}
		if json.NewDecoder(r.Body).Decode(&rpc) != nil {
			t.Error("malformed request")
			return
		}
		result := obj{"ok": false, "error": obj{"code": "session/agent-busy", "message": "private diagnostic"}}
		switch rpc.Method {
		case "session/list":
			result = obj{"ok": true, "value": obj{"items": []obj{{"sessionId": "main", "running": false}}}}
			listed <- struct{}{}
		case "session/prompt":
			switch rpc.Payload.Args.Request.RequestID {
			case "blocked", "old":
				waiting <- struct{}{}
				select {
				case <-release:
				case <-ctx.Done():
					return
				}
			case "unknown":
				rpc.RPCID = "unexpected"
			case "files":
				w.WriteHeader(403)
				return
			}
		default:
			t.Error("unexpected RPC")
		}
		_ = json.NewEncoder(w).Encode(obj{"type": "server-response", "rpcId": rpc.RPCID, "result": result})
	}
	connection := promptHost(t, s, handler)
	delivered := make(chan string, 12)
	s.alerts = &chatAlerts{
		emit: func(event string, v any) {
			if event == "chat:alert" {
				kind := v.(map[string]string)["kind"]
				if kind != "reset" && kind != "gone" {
					delivered <- "banner:" + kind
				}
			}
		},
		post: func(key, kind string, silent bool) error {
			if len(key) != 64 || strings.Contains(key, "private") || silent {
				t.Error("incorrect failure identity or sound")
			}
			delivered <- "post:" + kind
			return nil
		},
		dismiss: func(string) {}, clearAll: func() {},
	}
	sync := func(foreground bool) {
		t.Helper()
		if err := s.SyncChatAlerts(connection, foreground, "main", allAlerts); err != nil {
			t.Fatal("sync failed")
		}
	}
	wait := func(signal chan struct{}) {
		t.Helper()
		select {
		case <-signal:
		case <-ctx.Done():
			t.Fatal("fixture timed out")
		}
	}
	expect := func(want string) {
		t.Helper()
		select {
		case got := <-delivered:
			if got != want {
				t.Fatalf("wanted %s, got %s", want, got)
			}
		case <-ctx.Done():
			t.Fatal("missing", want)
		}
	}
	sync(true)
	wait(listed)
	send := func(id, request string) {
		if err := s.Send(ctx, id, "private", request, nil); err == nil {
			t.Error("send lost its original error")
		}
	}
	send("main", "viewed")
	send("other", "unknown")
	send("other", "visible")
	expect("banner:failed")
	// Dismissing the banner avoids migrating it on the next background edge.
	s.CloseChatBanner(connection, alertDigest(s.draftScope.owner, "other")+alertDigest("other", "rejected:visible"))
	finished := make(chan struct{}, 1)
	go func() { send("main", "blocked"); finished <- struct{}{} }()
	wait(waiting)
	sync(false)
	release <- struct{}{}
	wait(finished)
	expect("post:failed")
	if err := s.SendWithFiles(ctx, connection, "main", "private", "files", nil, []string{"receipt"}); err == nil {
		t.Fatal("file refusal lost")
	}
	expect("post:failed")
	scope, cancelScope := context.WithCancel(ctx)
	st := &stream{ctx: scope, cancel: cancelScope}
	s.streams["chat"] = st
	key := s.updateChatScope(st, "main", "snapshot")
	if _, err := s.SendDuringTurn(ctx, "main", key, "queue", "private", "turn", nil, nil); err == nil {
		t.Fatal("queued refusal lost")
	}
	expect("post:failed")
	go func() { send("main", "old"); finished <- struct{}{} }()
	wait(waiting)
	connection = promptHost(t, s, handler)
	sync(false)
	wait(listed)
	release <- struct{}{}
	wait(finished)
	send("main", "current")
	expect("post:failed")
	if len(delivered) != 0 {
		t.Fatal("stale Host emitted into replacement feed")
	}
}
