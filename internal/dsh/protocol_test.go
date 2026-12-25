package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func fixture(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	credential := uuid()
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "engine.local:3080" || r.Header.Get("Origin") != "" {
			t.Error("incorrect forwarded authority")
			return
		}
		if r.URL.Path == "/" {
			if r.URL.Query().Get("token") != credential || r.Method != "GET" {
				t.Error("invalid login request")
			}
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: credential})
			http.Redirect(w, r, "/unexpected-redirect", 303)
			return
		}
		if cookie, err := r.Cookie("dsh-auth-test"); err != nil || cookie.Value != credential || (r.URL.RawQuery != "" && r.URL.Path != rawFilePath) {
			t.Error("login scope lost")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		handler(w, r)
	}))
	t.Cleanup(host.Close)
	c, err := LoginWithDialer(t.Context(), "http://engine.local:3080", credential, func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != "engine.local:3080" {
			t.Error("unexpected destination")
		}
		return new(net.Dialer).DialContext(ctx, network, host.Listener.Addr().String())
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func serveWatch(t *testing.T, ctx context.Context, w http.ResponseWriter, r *http.Request, endpoint string, reply func(*websocket.Conn, string)) {
	t.Helper()
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		t.Error(err)
		return
	}
	defer conn.CloseNow()
	var events, open object
	if wsjson.Read(ctx, conn, &events) != nil || events["endpoint"] != "$events" ||
		wsjson.Write(ctx, conn, object{"type": "item", "streamId": events["streamId"], "value": object{"type": "ready", "clientId": "c"}}) != nil ||
		wsjson.Read(ctx, conn, &open) != nil {
		t.Error("watch mux handshake failed")
		return
	}
	if open["endpoint"] != endpoint || !reflect.DeepEqual(open["payload"], object{"args": object{}}) {
		t.Error("invalid watch payload")
		return
	}
	reply(conn, str(open["streamId"]))
}

func readCall(t *testing.T, r *http.Request) (string, object) {
	t.Helper()
	var envelope object
	if err := json.NewDecoder(r.Body).Decode(&envelope); err != nil {
		t.Error(err)
	}
	if r.Method != "POST" || envelope["type"] != "client-request" || r.URL.Path != "/api/"+str(envelope["method"]) {
		t.Error("invalid RPC envelope")
	}
	return str(envelope["rpcId"]), obj(obj(envelope["payload"])["args"])
}

func TestRPC(t *testing.T) {
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		id, args := readCall(t, r)
		response := object{"type": "server-response", "rpcId": id, "result": object{"ok": true}}
		switch r.URL.Path {
		case "/api/session/list":
			if obj(args["_request"]) == nil {
				t.Error("session/list needs _request")
			}
			response["rpcId"] = "wrong"
		case "/api/session/cancel":
			response["rpcId"] = "invalid-request"
			response["result"] = object{"ok": false, "error": object{"code": "session/not-found", "message": "gone"}}
		case "/api/agentPresets/list":
			w.WriteHeader(404) // Legacy Host without a preset catalog.
			return
		case "/api/session/create":
			w.WriteHeader(403)
			return
		case "/api/session/prompt":
			payload := obj(args["request"])
			parts := list(payload["content"])
			if payload["requestId"] != "stable" || payload["mode"] != "queue" || len(parts) != 2 || obj(parts[1])["type"] != "image" {
				t.Error("prompt payload diverged")
			}
		case "/api/workspaceFiles/readBytes":
			response["result"] = object{"ok": true, "value": object{"bytes": nil}}
			response["attachments"] = []object{{"codec": "bytes", "part": "file", "path": []string{"bytes"}}}
			writer := multipart.NewWriter(w)
			defer writer.Close()
			w.Header().Set("Content-Type", writer.FormDataContentType())
			meta, _ := writer.CreateFormField("metadata")
			json.NewEncoder(meta).Encode(response)
			writer.WriteField("file", "hello")
			return
		default:
			t.Error("unexpected RPC")
		}
		json.NewEncoder(w).Encode(response)
	})
	ctx := t.Context()
	if _, err := c.Sessions(ctx); !errors.Is(err, errProtocol) {
		t.Fatalf("rpcId mismatch accepted: %v", err)
	}
	if remote, ok := errors.AsType[*RemoteError](c.Cancel(ctx, "s")); !ok || remote.Code != "session/not-found" {
		t.Fatal("remote refusal not preserved")
	}
	_, err := c.Create(ctx, "", "")
	if status, ok := errors.AsType[*HTTPError](err); !ok || status.Status != 403 {
		t.Fatal("HTTP refusal not preserved")
	}
	if err = c.PromptWithImages(ctx, "s", "hello", "stable", []Image{{MediaType: "image/png", Data: "AA=="}}); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Call(ctx, "../private", nil); err == nil {
		t.Fatal("invalid endpoint accepted")
	}
	value, err := c.Call(ctx, "workspaceFiles/readBytes", nil)
	if err != nil || string(obj(value)["bytes"].([]byte)) != "hello" {
		t.Fatal("binary response", err)
	}
}

func TestDelete(t *testing.T) {
	for _, example := range []struct {
		label, capability, receipt string
		status                     int
		wantPost, ok               bool
	}{
		{"unsupported", `{"supported":true}`, "", 200, false, false},
		{"wrong id", `{"version":1,"supported":true}`, `{"deleted":true,"sessionId":"other"}`, 200, true, false},
		{"over size", `{"version":1,"supported":true}`, `{"deleted":true,"sessionId":"s"}` + strings.Repeat(" ", 8192), 200, true, false},
		{"refused", `{"version":1,"supported":true}`, `{"error":{"code":"writer-held","message":"private"}}`, 409, true, false},
		{"redirect", `{"version":1,"supported":true}`, "", 307, true, false},
		{"confirmed", `{"version":1,"supported":true}`, `{"deleted":true,"sessionId":"s"}`, 200, true, true},
	} {
		t.Run(example.label, func(t *testing.T) {
			posts := make(chan struct{}, 2)
			c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/dsh-go/v1/sessions/deletion":
					w.Write([]byte(example.capability))
				case "/dsh-go/v1/sessions/delete":
					if r.Method != "POST" {
						t.Error("expected POST")
					}
					posts <- struct{}{}
					if example.status == 307 {
						w.Header().Set("Location", "/unexpected-redirect")
					}
					w.WriteHeader(example.status)
					w.Write([]byte(example.receipt))
				default:
					t.Error("redirect or fallback attempted")
				}
			})
			err := c.Delete(t.Context(), "s")
			if (err == nil) != example.ok || (len(posts) == 1) != example.wantPost {
				t.Fatalf("unexpected outcome: %v", err)
			}
			if err != nil && strings.Contains(err.Error(), "private") {
				t.Fatal("raw refusal disclosed")
			}
		})
	}
}

func TestWatchMux(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	observed := make(chan bool, 1)
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/$events/result" {
			id, args := readCall(t, r)
			if args["clientId"] != "current" || args["eventId"] != "approval" || obj(args["outcome"])["value"] != "allowed-once" {
				t.Error("incorrect approval")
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
			var f object
			if err := wsjson.Read(ctx, conn, &f); err != nil {
				t.Error(err)
			}
			return f
		}
		send := func(id any, value object) {
			if err := wsjson.Write(ctx, conn, object{"type": "item", "streamId": id, "value": value}); err != nil {
				t.Error(err)
			}
		}
		events := read()
		if events["endpoint"] != "$events" {
			t.Error("expected $events first")
		}
		send(events["streamId"], object{"type": "ready", "clientId": "current"})
		follow := read()
		if follow["endpoint"] != "session/follow" {
			t.Error("missing follow")
		}
		id := follow["streamId"]
		send(id, object{"type": "snapshot", "cursor": -1, "records": []any{}})
		approval := object{"type": "waterfall", "event": "approval/request", "eventId": "approval", "agentId": "s", "request": object{"toolName": "test"}}
		send(events["streamId"], approval)
		send(events["streamId"], approval)
		send(id, object{"type": "event", "event": object{"seq": 0, "type": "turn/start"}})
		closed := read()
		observed <- closed["type"] == "cancel" && closed["streamId"] == id
	})
	watch, stop := context.WithCancel(ctx)
	defer stop()
	approvals, resolved := 0, false
	err := c.Watch(watch, "s", func(e Event) {
		switch e.Type {
		case "approval":
			approvals++
			if err := c.Respond(ctx, e.EventID, "allowed-once", nil); err != nil {
				t.Error(err)
			}
		case "resolved":
			resolved = true
			stop()
		}
	})
	if !errors.Is(err, context.Canceled) || !resolved || approvals != 1 {
		t.Fatalf("watch result %v / %d / %t", err, approvals, resolved)
	}
	select {
	case ok := <-observed:
		if !ok {
			t.Fatal("wrong stream cancelled")
		}
	case <-ctx.Done():
		t.Fatal("cancel did not reach host")
	}
}

func TestDuplex(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.CloseNow()
		read := func() object {
			var f object
			if err := wsjson.Read(ctx, conn, &f); err != nil {
				t.Error(err)
			}
			return f
		}
		events := read()
		wsjson.Write(ctx, conn, object{"type": "item", "streamId": events["streamId"], "value": object{"type": "ready", "clientId": "test"}})
		stream := read()
		id := stream["streamId"]
		if stream["endpoint"] != "terminal/attach" {
			t.Error("missing terminal attach")
		}
		if frame := read(); frame["streamId"] != id || frame["type"] != "item" || frame["value"] != "in" {
			t.Error("bad uplink")
		}
		if frame := read(); frame["streamId"] != id || frame["type"] != "end" {
			t.Error("missing uplink half-close")
		}
		if err := wsjson.Write(ctx, conn, object{"type": "item", "streamId": id, "value": "out"}); err != nil {
			t.Error(err)
		}
		if err := wsjson.Write(ctx, conn, object{"type": "end", "streamId": id}); err != nil {
			t.Error(err)
		}
	})
	input := make(chan any, 1)
	input <- "in"
	close(input)
	var output any
	err := c.Duplex(ctx, "terminal/attach", nil, input, func(next any) { output = next })
	if err != nil || output != "out" {
		t.Fatalf("duplex: %v / %v", output, err)
	}
}

func TestReadyRequired(t *testing.T) {
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.CloseNow()
		var f object
		if err := wsjson.Read(t.Context(), conn, &f); err != nil {
			t.Error(err)
		}
		wsjson.Write(t.Context(), conn, object{"type": "item", "streamId": f["streamId"], "value": object{"type": "emit"}})
	})
	err := c.Subscribe(t.Context(), "job/list", nil, func(any) { t.Fatal("unexpected delivery") })
	if !errors.Is(err, errProtocol) {
		t.Fatalf("missing ready accepted: %v", err)
	}
}
