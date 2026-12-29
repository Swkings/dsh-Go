//go:build server && ohos

package main

import "testing"

func TestCordisBindings(t *testing.T) {
	replies := make(chan []byte, 1)
	b, err := open(func(raw []byte) { replies <- raw }, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	for _, payload := range [][]byte{
		message(t, b, "CordisInventory", "retired"),
		message(t, b, "StopCordisPlugin", "retired", "revision"),
		message(t, b, "RemoveCordisPlugin", "retired", "revision"),
	} {
		if !b.send(payload) || companionFrame[response](t, replies).Error != "dsh/disconnected" {
			t.Fatal("dynamic plugin operation did not reach the connection check")
		}
	}
}
