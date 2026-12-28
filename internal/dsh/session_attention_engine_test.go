package dsh_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func TestSessionAttentionEngine(t *testing.T) {
	base, secret := startApprovalEngine(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	c, err := dsh.Login(ctx, base, secret)
	if err != nil {
		t.Fatal("login failed")
	}
	defer c.Close()
	id, err := c.Create(ctx, "", "")
	if err != nil {
		t.Fatal("create failed")
	}
	list, chat, other := make(chan dsh.Event, 16), make(chan dsh.Event, 16), make(chan dsh.Event, 16)
	forward := func(out chan dsh.Event) func(dsh.Event) {
		return func(e dsh.Event) {
			select {
			case out <- e:
			case <-ctx.Done():
			}
		}
	}
	wait := func(events <-chan dsh.Event, kind string) dsh.Event {
		t.Helper()
		for {
			select {
			case <-ctx.Done():
				t.Fatal("missing", kind)
			case e := <-events:
				if events != chat && e.Type != "ready" && e.Type != "sessions" && e.Type != "status" && e.Type != "attention" {
					t.Fatal("unexpected event in session list")
				}
				if e.Type == kind {
					return e
				}
			}
		}
	}
	go c.WatchSessions(ctx, forward(list))
	wait(list, "ready")
	if err := c.Prompt(ctx, id, "check", "f3ad52ca-d030-4fd5-b627-32fc8ab16775"); err != nil {
		t.Fatal("prompt failed")
	}
	want := dsh.Event{Type: "attention", Pending: map[string]string{id: "approval"}}
	if !reflect.DeepEqual(wait(list, "attention"), want) {
		t.Fatal("wrong attention snapshot")
	}
	// A fresh connection receives the Host's replay and later its cancellation.
	peer, err := dsh.Login(ctx, base, secret)
	if err != nil {
		t.Fatal("second login failed")
	}
	defer peer.Close()
	go peer.WatchSessions(ctx, forward(other))
	if !reflect.DeepEqual(wait(other, "attention"), want) {
		t.Fatal("missing attention on second connection")
	}
	// Opening the chat after the marker appeared must still deliver a usable card.
	go c.Watch(ctx, id, forward(chat))
	card := wait(chat, "approval")
	if card.ToolName != "interop" || card.EventID == "" {
		t.Fatal("wrong approval")
	}
	if err := c.Respond(ctx, card.EventID, "rejected", nil); err != nil {
		t.Fatal("approval response failed")
	}
	if wait(chat, "resolved").EventID != card.EventID || len(wait(list, "attention").Pending) != 0 {
		t.Fatal("approval not cleared from chat and session list")
	}
	if len(wait(other, "attention").Pending) != 0 {
		t.Fatal("Host cancellation did not clear the second connection")
	}
}
