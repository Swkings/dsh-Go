//go:build server && ohos

package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func companionBridge(t *testing.T, native bool) (*bridge, chan []byte, chan []byte, *atomic.Bool) {
	t.Helper()
	var fail atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/":
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: "fixture"})
			http.Redirect(w, r, "/test", http.StatusSeeOther)
		case "/dsh-go/v1/companion", "/dsh-go/v1/companion/memories", "/dsh-go/v1/companion/events":
			if fail.Load() {
				w.WriteHeader(http.StatusForbidden)
				io.WriteString(w, `{"error":{"code":"companion/forbidden","message":"private"}}`)
				return
			}
			io.WriteString(w, `{"storeId":"private","revision":7,"asOf":1000,"state":{"activity":"play","activityUntil":4500,"thought":"private"},"widgetError":"private"}`)
		case "/dsh-go/v1/companion/export":
			io.WriteString(w, `{"storeId":"private","revision":7,"schema":"dsh-go/companion-export","memories":[{"text":"private"}]}`)
		case "/dsh-go/v1/companion/tasks/capabilities":
			io.WriteString(w, `{"v":1,"hostStoreId":"tasks","durableAcceptance":true,"kinds":["host.find_draft"],"afterExit":["continue"],"sourceRead":true,"artifactRead":false,"pauseBehavior":"waiting"}`)
		case "/dsh-go/v1/companion/tasks/one/sources/ref":
			query := r.URL.Query()
			if r.Method != "GET" || len(query) != 2 || query.Get("hostStoreId") != "tasks" || query.Get("hostExecutionId") != "run" {
				t.Error("wrong source identity")
			}
			io.WriteString(w, `{"v":1,"hostStoreId":"tasks","taskId":"one","hostExecutionId":"run","taskRev":1,"sourceRef":"ref","stepKey":"readInputs","relativePath":"a.txt","version":"old","mediaType":"text/plain","status":"available","content":"原文","reason":null}`)
		default:
			t.Error("unexpected host endpoint")
		}
	}))
	t.Cleanup(server.Close)
	requests, replies := make(chan []byte, 4), make(chan []byte, 4)
	var dispatch func([]byte)
	if native {
		dispatch = func(raw []byte) { requests <- raw }
	}
	b, err := open(func(raw []byte) { replies <- raw }, dispatch, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if b.emit != nil {
			b.close()
		}
	})
	if _, err := b.service.Connect(t.Context(), server.URL+"/?token=fixture"); err != nil {
		t.Fatal(err)
	}
	return b, requests, replies, &fail
}

func companionFrame[T any](t *testing.T, ch <-chan []byte) T {
	t.Helper()
	var frame T
	select {
	case raw := <-ch:
		if json.Unmarshal(raw, &frame) != nil {
			t.Fatal("bad frame")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("missing frame")
	}
	return frame
}

func receipt(cmd command, state any) []byte {
	raw, _ := json.Marshal(map[string]any{"id": cmd.ID, "state": state})
	return raw
}

func TestCompanionWidget(t *testing.T) {
	b, requests, replies, fail := companionBridge(t, true)
	state := message(t, b, "Companion", "state", nil)
	for _, result := range []string{"saved", "companion/widget-failed", "invalid private detail"} {
		if !b.send(state) {
			t.Fatal("state refused")
		}
		cmd := companionFrame[command](t, requests)
		if cmd.Action != "widget.update" || cmd.Value == nil || *cmd.Value != `{"activity":"play","remainingMs":3500}` {
			t.Fatal("incorrect widget payload or sensitive fields")
		}
		if !b.complete(receipt(cmd, result)) {
			t.Fatal("receipt refused")
		}
		reply := companionFrame[response](t, replies)
		doc, _ := reply.Result.(map[string]any)
		if reply.Error != "" || doc["revision"] != 7.0 || doc["storeId"] != "private" {
			t.Fatal("host snapshot lost")
		}
		var want any
		if result != "saved" {
			want = "companion/widget-failed"
		}
		if doc["widgetError"] != want {
			t.Fatal("wrong widget error")
		}
	}
	generation, _ := b.service.PromptConnection()
	for _, op := range []string{"state", "memories", "interact"} {
		b.send(message(t, b, "Companion", op, map[string]any{"connection": generation, "storeId": "private"}))
		if reply := companionFrame[response](t, replies); reply.Error != "" || len(requests) > 0 {
			t.Fatal("unrequested widget update", op)
		}
	}
	fail.Store(true)
	b.send(state)
	if reply := companionFrame[response](t, replies); reply.Error != "companion/forbidden" || reply.Result != nil || len(requests) > 0 {
		t.Fatal("lost host error")
	}
}

func TestCompanionWithoutNative(t *testing.T) {
	b, _, replies, _ := companionBridge(t, false)
	b.send(message(t, b, "Companion", "state", nil))
	reply := companionFrame[response](t, replies)
	doc, _ := reply.Result.(map[string]any)
	if reply.Error != "" || doc["revision"] != 7.0 || doc["widgetError"] != nil {
		t.Fatal("native support required for reading state")
	}
}

func TestCompanionTaskSource(t *testing.T) {
	b, requests, replies, _ := companionBridge(t, true)
	generation, _ := b.service.PromptConnection()
	params := map[string]any{"connection": generation}
	b.send(message(t, b, "Companion", "taskCapabilities", params))
	reply := companionFrame[response](t, replies)
	capabilities, _ := reply.Result.(map[string]any)
	if reply.Error != "" || capabilities["sourceRead"] != true {
		t.Fatal("task capabilities unavailable", reply.Error)
	}
	params["hostStoreId"] = capabilities["hostStoreId"]
	params["taskId"], params["hostExecutionId"], params["sourceRef"] = "one", "run", "ref"
	b.send(message(t, b, "Companion", "taskSource", params))
	reply = companionFrame[response](t, replies)
	source, _ := reply.Result.(map[string]any)
	if reply.Error != "" || source["content"] != "原文" || len(requests) != 0 {
		t.Fatal("task source was lost or forwarded to the widget", reply.Error)
	}
}

func TestCompanionWidgetRetire(t *testing.T) {
	t.Run("before dispatch", func(t *testing.T) {
		b, requests, _, _ := companionBridge(t, true)
		snapshot, err := b.service.Companion(t.Context(), "state", nil)
		if err != nil {
			t.Fatal(err)
		}
		b.service.Disconnect()
		args := []json.RawMessage{json.RawMessage(`"state"`), json.RawMessage("null")}
		if code := b.companionWidget(t.Context(), args, snapshot); code != "companion/store-changed" || len(requests) != 0 {
			t.Fatal("expired generation enqueued an update")
		}
	})
	for _, op := range []string{"cancel", "disconnect", "close"} {
		t.Run(op, func(t *testing.T) {
			b, requests, replies, _ := companionBridge(t, true)
			b.send(message(t, b, "Companion", "state", nil))
			cmd := companionFrame[command](t, requests)
			ack := receipt(cmd, "saved")
			switch op {
			case "cancel":
				b.send([]byte(`{"cancel":"Companion"}`))
			case "close":
				b.close()
			case "disconnect":
				b.service.Disconnect()
				b.complete(ack)
				if r := companionFrame[response](t, replies); r.Error != "companion/store-changed" || r.Result != nil {
					t.Fatal("old generation accepted")
				}
			}
			b.calls.Wait()
			if len(replies) > 0 || len(requests) > 0 || b.complete(ack) {
				t.Fatal("leaked result, queued update or late receipt")
			}
		})
	}
}

func TestCompanionNativeExport(t *testing.T) {
	b, requests, replies, _ := companionBridge(t, true)
	generation, _ := b.service.PromptConnection()
	b.send(message(t, b, "ExportCompanion", generation, "private", 6))
	if reply := companionFrame[response](t, replies); reply.Error != "companion/conflict" || len(requests) > 0 {
		t.Fatal("stale export accepted")
	}
	b.send(message(t, b, "ExportCompanion", generation, "private", 7))
	cache := t.TempDir()
	cmd := companionFrame[command](t, requests)
	if cmd.Action != "export.cache" || cmd.Value != nil || !b.complete(receipt(cmd, cache)) {
		t.Fatal("missing export request")
	}
	cmd = companionFrame[command](t, requests)
	if cmd.Action != "export.save" || cmd.Value == nil || *cmd.Value != "DSH Go Companion.json" {
		t.Fatal("unsafe file request")
	}
	file := filepath.Join(cache, "dsh-document-export", *cmd.Value)
	raw, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(raw), `"text": "private"`) {
		t.Fatal("missing memory")
	}
	if !b.complete(receipt(cmd, "saved")) {
		t.Fatal("save receipt rejected")
	}
	if reply := companionFrame[response](t, replies); reply.Result != true || reply.Error != "" {
		t.Fatal("save rejected")
	}
	if _, err = os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("staging file retained")
	}
}
