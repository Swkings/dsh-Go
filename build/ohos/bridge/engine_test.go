//go:build server && ohos

package main

import "testing"

func TestMobileRestartCannotReachArkWeb(t *testing.T) {
	for _, embedded := range []bool{false, true} {
		requests, replies := make(chan []byte, 1), make(chan []byte, 1)
		b, err := open(func(raw []byte) { replies <- raw }, func(raw []byte) { requests <- raw }, embedded)
		if err != nil {
			t.Fatal(err)
		}
		defer b.close()
		if !b.send(message(t, b, "MobileEngine", "restart:1")) {
			t.Fatal("missing command binding")
		}
		if companionFrame[response](t, replies).Error != "mobile/invalid-action" || len(requests) != 0 {
			t.Fatal("restart must never reach the embedded Node environment")
		}
	}
}

func TestBackgroundProtectionRequiresEmbeddedEngine(t *testing.T) {
	for _, embedded := range []bool{false, true} {
		requests, replies := make(chan []byte, 1), make(chan []byte, 1)
		b, err := open(func(raw []byte) { replies <- raw }, func(raw []byte) { requests <- raw }, embedded)
		if err != nil {
			t.Fatal(err)
		}
		defer b.close()
		for _, action := range []string{"background", "background-enable", "background-disable"} {
			if !b.send(message(t, b, "MobileEngine", action)) {
				t.Fatal("missing command binding")
			}
			if !embedded {
				if companionFrame[response](t, replies).Error != "mobile/invalid-action" || len(requests) != 0 {
					t.Fatal("remote-only document reached a local task")
				}
				continue
			}
			cmd := companionFrame[command](t, requests)
			state := map[string]any{"supported": true, "permissionStatus": "eligible", "taskEnabled": action == "background-enable", "private": true}
			if cmd.Action != action || cmd.Value != nil || !b.complete(receipt(cmd, state)) {
				t.Fatal("wrong background request or reply")
			}
			reply := companionFrame[response](t, replies)
			result, ok := reply.Result.(map[string]any)
			if reply.Error != "" || !ok || result["private"] != nil || result["taskEnabled"] != state["taskEnabled"] {
				t.Fatal("invalid public background reply")
			}
		}
	}
}
