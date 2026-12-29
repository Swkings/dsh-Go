//go:build server && ohos

package main

import "testing"

func TestPermissionDefaultsBindings(t *testing.T) {
	replies := make(chan []byte, 1)
	b, err := open(func(raw []byte) { replies <- raw }, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	for _, payload := range [][]byte{
		message(t, b, "ReadPermissionDefaults", "retired"),
		message(t, b, "SetPermissionDefault", "retired", 10, "read-only", false),
	} {
		if !b.send(payload) || companionFrame[response](t, replies).Error != "dsh/disconnected" {
			t.Fatal("permission setting did not reach the connection check")
		}
	}
}
