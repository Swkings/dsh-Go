package desktop

import (
	"context"
	"crypto/rand"
	"net/url"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestDeliveryIdleEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	events := make(chan dsh.Event, 16)
	s := New(func(name string, value any) {
		if name == "chat" {
			select {
			case events <- value.(dsh.Event):
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	defer cancel()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal(err)
	}
	id, err := s.Create(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Watch(id, -1, watchConnection(t, s)); err != nil {
		t.Fatal(err)
	}
	const reply = "[dsh-ui reply] Destination\nHarbor"
	key := rand.Text()
	sent := false
	for {
		select {
		case <-ctx.Done():
			t.Fatal("no durable card reply")
		case e := <-events:
			if !sent && e.Type == "snapshot" {
				mode, err := s.SendDuringTurn(ctx, id, e.Scope, "idle", reply, key, nil, nil)
				if err != nil || mode != "queue" {
					t.Fatal("idle delivery", mode, err)
				}
				sent = true
			}
			if m := e.Message; m != nil && m.Role == "user" {
				if e.SessionID != id || m.Text != reply || m.RequestID != key || len(m.Attachments) != 0 {
					t.Fatal("wrong card reply or request identity")
				}
				return
			}
		}
	}
}
