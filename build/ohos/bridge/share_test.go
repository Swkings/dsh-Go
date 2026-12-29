//go:build server && ohos

package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestOHOSShare(t *testing.T) {
	b, requests, replies, _ := companionBridge(t, true)
	const ticket = "text:a2823a2e-43b2-4b33-8644-2133b4259c5f"
	const web = "https://example.invalid/"
	send := func(name string, args ...any) {
		t.Helper()
		if !b.send(message(t, b, name, args...)) {
			t.Fatal("request refused")
		}
	}
	finish := func(action string, value map[string]string) response {
		t.Helper()
		cmd := companionFrame[command](t, requests)
		if cmd.Action != action || (action == "share.pending") != (cmd.Value == nil) || cmd.Value != nil && *cmd.Value != ticket {
			t.Fatal("unexpected private command")
		}
		if !b.complete(receipt(cmd, value)) {
			t.Fatal("receipt refused")
		}
		return companionFrame[response](t, replies)
	}
	send("PendingReplay")
	if got := finish("share.pending", map[string]string{"id": ticket, "text": "not for the page"}); got.Error != "" || got.Result != ticket {
		t.Fatal("pending must return only a ticket")
	}
	for _, tt := range []struct{ name, text, title, code, want, fail string }{
		{"link", " " + web + " ", "Source", "", "Source\n" + web, ""},
		{"duplicate", web, "example", "", web, ""},
		{"plain", " hello \n world ", "Source", "", "hello \n world", ""},
		{"empty", " ", "", "", "", "share/invalid"},
		{"private", "password=synthetic", "", "", "", "share/private"},
		{"nul", "hi\x00", "", "", "", "share/invalid"},
		{"exact", strings.Repeat("😀", 100000), "", "", strings.Repeat("😀", 100000), ""},
		{"large", strings.Repeat("😀", 100001), "", "", "", "share/too-large"},
		{"reported", "", "", "share/too-large", "", "share/too-large"},
		{"native", "", "", "provider detail", "", "share/read"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			send("ResolveReplay", ticket, true)
			got := finish("share.preview", map[string]string{"id": ticket, "text": tt.text, "title": tt.title, "error": tt.code})
			if got.Error != tt.fail || tt.fail != "" && got.Result != nil {
				t.Fatal("unexpected preview disposition")
			}
			if tt.fail == "" {
				result, _ := got.Result.(map[string]any)
				if len(result) != 1 || result["text"] != tt.want {
					t.Fatal("expected only reviewed text")
				}
			}
		})
	}
	send("ResolveReplay", ticket, true)
	if got := finish("share.preview", map[string]string{"id": "other", "text": "wrong"}); got.Error != "share/stale" || got.Result != nil {
		t.Fatal("changed ticket returned text")
	}

	for _, args := range [][]any{{"photos:" + ticket, true}, {web, true}, {"text:invalid", false}, {ticket, nil}, {ticket, "true"}, {ticket, true, "extra"}} {
		send("ResolveReplay", args...)
		if got := companionFrame[response](t, replies); got.Error == "" || got.Result != nil || len(requests) > 0 {
			t.Fatal("invalid ticket reached native")
		}
	}
	if permitted("ReadSharedAttachment", []json.RawMessage{}) || permitted("PendingReplay", []json.RawMessage{nil}) {
		t.Fatal("unexpected scope")
	}

	send("ResolveReplay", ticket, true)
	cmd := companionFrame[command](t, requests)
	b.service.Disconnect()
	if !b.complete(receipt(cmd, map[string]string{"id": ticket, "text": "old connection"})) {
		t.Fatal("missing private receipt")
	}
	if got := companionFrame[response](t, replies); got.Result != nil || got.Error != "dsh/disconnected" {
		t.Fatal("old owner accepted")
	}
	send("ResolveReplay", ticket, true)
	if got := companionFrame[response](t, replies); got.Error != "dsh/disconnected" || len(requests) > 0 {
		t.Fatal("disconnected preview attempted")
	}
	send("ResolveReplay", ticket, false)
	if got := finish("share.cancel", map[string]string{"id": ticket}); got.Result != nil || got.Error != "" {
		t.Fatal("cancel must work offline")
	}
}
