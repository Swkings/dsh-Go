//go:build server && ohos

package main

import "testing"

func TestHostPluginsBindings(t *testing.T) {
	replies := make(chan []byte, 1)
	b, err := open(func(raw []byte) { replies <- raw }, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	for _, payload := range [][]byte{
		message(t, b, "ReadHostPlugins", "retired", true),
		message(t, b, "ReadNativePanels", "retired", "en"),
		message(t, b, "ReadNativePanel", "retired", "en", "revision"),
		message(t, b, "ReadSessionPanels", "chat", "retired", "en"),
		message(t, b, "ReadSessionPanel", "chat", "retired", "en", "revision"),
		message(t, b, "InvokeNativePanelCopy", "retired", "en", "revision", "preview"),
		message(t, b, "SetHostPlugin", "retired", false, "revision", true),
	} {
		if !b.send(payload) || companionFrame[response](t, replies).Error != "dsh/disconnected" {
			t.Fatal("plugin operation did not reach the connection check")
		}
	}
}
