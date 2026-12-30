//go:build server && ohos

package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func alertBridge(t *testing.T) (*bridge, chan []byte, chan []byte) {
	t.Helper()
	requests, replies := make(chan []byte, 4), make(chan []byte, 4)
	b, err := open(func(raw []byte) { replies <- raw }, func(raw []byte) { requests <- raw }, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if b.emit != nil {
			b.close()
		}
	})
	return b, requests, replies
}

func TestChatAlertPrivateRoute(t *testing.T) {
	start := func() (*bridge, chan []byte, chan []byte) {
		t.Helper()
		b, requests, replies := alertBridge(t)
		taken := make(chan string, 1)
		go func() { taken <- b.service.TakeChatAlertClick() }()
		sweep := companionFrame[command](t, requests)
		if sweep.Action != "alert.clear" || !b.complete(receipt(sweep, "ok")) || <-taken != "" {
			t.Fatal("first offline read must clear stale system notifications")
		}
		return b, requests, replies
	}
	b, requests, replies := start()
	key := strings.Repeat("a", 64)
	done := make(chan error, 1)
	go func() {
		_, err := b.alerts.command("approval", key, true)
		done <- err
	}()
	read := companionFrame[command](t, requests)
	if read.Action != "alertKey.read" || !b.complete(receipt(read, map[string]any{"ok": true, "value": nil})) {
		t.Fatal("missing encrypted record lookup")
	}
	write := companionFrame[command](t, requests)
	if write.Action != "alertKey.write" || write.Value == nil || !b.complete(receipt(write, map[string]any{"ok": true})) {
		t.Fatal("first post must persist its install key before publication")
	}
	post := companionFrame[command](t, requests)
	var payload struct {
		alertRoute
		Option bool
	}
	if post.Action != "alert.approval" || post.Value == nil || json.Unmarshal([]byte(*post.Value), &payload) != nil ||
		payload.Key != key || !payload.Option || len(payload.Proof) != 64 || strings.Contains(*post.Value, *write.Value) {
		t.Fatal("invalid public notification envelope")
	}
	probe, _ := json.Marshal(map[string]string{"chatAlertPending": post.ID})
	if b.send(probe) || !b.complete(probe) || !b.complete(probe) {
		t.Fatal("only the native host can check an active post without accepting it")
	}
	if !b.complete(receipt(post, "ok")) || <-done != nil || b.complete(probe) {
		t.Fatal("post acknowledgement failed")
	}
	click := func(route alertRoute) []byte {
		raw, _ := json.Marshal(map[string]any{"chatAlertClick": route})
		return raw
	}
	tap := click(payload.alertRoute)
	if b.send(tap) || b.complete(click(alertRoute{"invalid", payload.Proof})) ||
		b.complete([]byte(`{"id":"unexpected","state":"ok","chatAlertClick":`+*post.Value+`}`)) {
		t.Fatal("accepted a page tap, malformed route or mixed receipt")
	}
	if b.service.TakeChatAlertClick() != "" || !b.complete(tap) ||
		companionFrame[event](t, replies).Name != "chat:alert-click" || b.service.TakeChatAlertClick() != key ||
		b.service.TakeChatAlertClick() != "" || len(requests) != 0 {
		t.Fatal("warm tap must wake only the active page, once")
	}
	for _, action := range []string{"live.running", "live.approval", "live.question", "live.clear"} {
		want := payload.alertRoute
		if action == "live.clear" {
			want = alertRoute{}
		}
		go func() {
			_, err := b.alerts.command(action, want.Key, false)
			done <- err
		}()
		cmd := companionFrame[command](t, requests)
		var progress struct {
			alertRoute
			Option bool
		}
		if cmd.Action != "alert."+action || cmd.Value == nil || json.Unmarshal([]byte(*cmd.Value), &progress) != nil ||
			progress.alertRoute != want || progress.Option || !b.complete(receipt(cmd, "ok")) || <-done != nil {
			t.Fatal("progress must use the same signed route and clear without a target", action)
		}
	}
	b.close()
	if b.complete(tap) {
		t.Fatal("retired document accepted tap")
	}

	// A different application can target the exported ability. Substituting a
	// different conversation on an otherwise valid tap must not wake the page.
	cold, requests, replies := start()
	if cold.service.TakeChatAlertClick() != "" || !cold.complete(click(alertRoute{strings.Repeat("b", 64), payload.Proof})) {
		t.Fatal("missing cold verification")
	}
	read = companionFrame[command](t, requests)
	if read.Action != "alertKey.read" || !cold.complete(receipt(read, map[string]any{"ok": true, "value": *write.Value})) ||
		!cold.complete(tap) || companionFrame[event](t, replies).Name != "chat:alert-click" ||
		cold.service.TakeChatAlertClick() != key || len(requests) != 0 || len(replies) != 0 {
		t.Fatal("cold verification must accept only the unmodified route, without writing a key")
	}
}

func TestChatAlertUnsubscribe(t *testing.T) {
	for _, op := range []string{"unsubscribe", "close"} {
		t.Run(op, func(t *testing.T) {
			b, requests, _ := alertBridge(t)
			done := make(chan error, 1)
			go func() {
				_, err := b.service.ChatAlertPermission(true)
				done <- err
			}()
			cmd := companionFrame[command](t, requests)
			if cmd.Action != "alert.permission" {
				t.Fatal("wrong permission operation")
			}
			if op == "unsubscribe" {
				b.alerts.listen(nil)
			} else {
				b.close()
			}
			select {
			case err := <-done:
				if err != errAlert || b.complete(receipt(cmd, "granted")) {
					t.Fatal("permission result survived teardown")
				}
			case <-time.After(time.Second):
				t.Fatal("teardown left native permission receipt pending")
			}
		})
	}
}

func TestChatAlertUnknownPermission(t *testing.T) {
	b, requests, replies := alertBridge(t)
	if !b.send(message(t, b, "ChatAlertPermission", "true")) || companionFrame[response](t, replies).Error != "ohos/unsupported" {
		t.Fatal("permission request must use a boolean")
	}
	if !b.send(message(t, b, "ChatAlertPermission", false)) ||
		!b.complete(receipt(companionFrame[command](t, requests), "private failure")) ||
		companionFrame[response](t, replies).Error != errAlert.Error() {
		t.Fatal("unknown native status must fail without leaking platform details")
	}
}

func TestChatAlertReceiptCancellation(t *testing.T) {
	b, requests, _ := alertBridge(t)
	for range 20 {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			_, err := b.requestNative(ctx, command{Action: "alert.completed"})
			done <- err
		}()
		cmd := companionFrame[command](t, requests)
		cancel()
		accepted := b.complete(receipt(cmd, "ok"))
		probe, _ := json.Marshal(map[string]string{"chatAlertPending": cmd.ID})
		if accepted != (<-done == nil) || b.complete(probe) {
			t.Fatal("Go and the native tray disagreed about ownership of a late post")
		}
	}
}
