//go:build server && ohos

package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestRecordingCancelRetiresPermission(t *testing.T) {
	commands := make(chan []byte, 2)
	b, err := open(func([]byte) { t.Error("unexpected web reply") }, func(raw []byte) { commands <- raw }, false)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	document, retire := context.WithTimeout(t.Context(), 5*time.Second)
	defer retire()
	read := func(action string) command {
		t.Helper()
		var next command
		select {
		case raw := <-commands:
			if json.Unmarshal(raw, &next) != nil || next.Action != action || next.Value == nil {
				t.Fatal("unexpected recording command")
			}
		case <-document.Done():
			t.Fatal("missing " + action)
		}
		return next
	}
	complete := func(cmd command) bool {
		raw, _ := json.Marshal(map[string]any{"id": cmd.ID, "state": map[string]any{"error": "", "length": 0}})
		return b.complete(raw)
	}
	record := b.recorder(document)
	ctx, cancel := context.WithCancel(document)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, _, err := record(ctx, "start", "1:sample", 12)
		result <- err
	}()
	start := read("record.start")
	cancel()
	stop := read("record.cancel")
	if *stop.Value != `{"id":"1:sample","seconds":0}` || complete(start) || !complete(stop) {
		t.Fatal("cancel must release the same recording and reject late permission results")
	}
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
