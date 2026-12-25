//go:build server && ohos

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
	"github.com/Swkings/dsh-Go/internal/vault"
)

func TestDraftReceipts(t *testing.T) {
	requests := make(chan []byte, 1)
	b, err := open(func([]byte) { t.Error("private receipt sent to page") }, func(raw []byte) { requests <- raw }, false)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	if b.service.HasMobileEngine() {
		t.Fatal("storage alone cannot advertise an engine")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	s := nativeStore{ctx, b, "draft"}
	for _, tc := range []struct {
		state string
		want  error
	}{
		{`{"ok":true,"value":null}`, nil},
		{`{"ok":true}`, vault.ErrInvalid},
		{`{"ok":true,"value":[]}`, vault.ErrInvalid},
		{`{"error":"ignored error detail"}`, vault.ErrUnavailable},
		{`{"error":"vault/invalid"}`, vault.ErrInvalid},
	} {
		done := make(chan error, 1)
		go func() {
			_, err := s.Read()
			done <- err
		}()
		var cmd command
		select {
		case raw := <-requests:
			if json.Unmarshal(raw, &cmd) != nil || cmd.Action != "draft.read" || cmd.Value != nil {
				t.Fatal("unexpected read command")
			}
		case <-ctx.Done():
			t.Fatal("missing native read")
		}
		reply, _ := json.Marshal(map[string]any{"id": cmd.ID, "state": json.RawMessage(tc.state)})
		if !b.complete(reply) || b.complete(reply) {
			t.Fatal("invalid native reply routing")
		}
		if err := <-done; !errors.Is(err, tc.want) {
			t.Fatalf("unexpected read error %v", err)
		}
	}
}

func TestRetireDuringDraftRead(t *testing.T) {
	base, token := testengine.Start(t)
	requests := make(chan []byte, 1)
	b, err := open(func([]byte) { t.Error("stale reply") }, func(raw []byte) { requests <- raw }, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.service.Connect(t.Context(), base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal("isolated engine login failed")
	}
	if !b.send(message(t, b, "LoadDrafts")) {
		t.Fatal("draft binding rejected")
	}
	select {
	case <-requests:
	case <-time.After(5 * time.Second):
		t.Fatal("missing native read")
	}
	b.close()
	done := make(chan struct{})
	go func() { b.calls.Wait(); close(done) }()
	select {
	case <-done:
		if len(b.receipts) != 0 {
			t.Fatal("native receipt leaked")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("close stranded a vault caller")
	}
}
