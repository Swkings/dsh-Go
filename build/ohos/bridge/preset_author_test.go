//go:build server && ohos

package main

import "testing"

func TestPresetAuthorBindings(t *testing.T) {
	replies := make(chan []byte, 1)
	b, err := open(func(raw []byte) { replies <- raw }, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	for _, call := range [][]byte{
		message(t, b, "ReadPresetTemplate", "retired", "standard", false),
		message(t, b, "BuildPresetFiles", "retired", map[string]any{"baseId": "standard", "enabled": []bool{true}}, ""),
	} {
		if !b.send(call) || companionFrame[response](t, replies).Error != "dsh/disconnected" {
			t.Fatal("preset authoring must verify the connection")
		}
	}
}
