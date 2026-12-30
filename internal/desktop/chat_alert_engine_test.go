package desktop

import (
	"context"
	"crypto/rand"
	"net/url"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/mobile"
)

// Intercept only the native notification transport. DSH must keep the original
// request pending while the user opens the app and follows the conversation.
func TestChatAlertServiceEngine(t *testing.T) {
	base, secret := approvalEngine(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	received := make(chan string, 2)
	s := New(func(name string, data any) {
		if name == "chat" {
			e := data.(dsh.Event)
			if e.Type == "approval" {
				received <- e.EventID
			}
		}
	})
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(secret)); err != nil {
		t.Fatal("isolated login failed")
	}
	id, err := s.Create(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	connection, err := s.PromptConnection()
	if err != nil {
		t.Fatal(err)
	}
	posted, dismissed := make(chan postedAlert, 4), make(chan string, 4)
	progress := make(chan mobile.ChatActivity, 8)
	prefs := allAlerts
	prefs.Live = true
	s.alerts = &chatAlerts{
		live:     func(next mobile.ChatActivity) error { progress <- next; return nil },
		emit:     s.emit,
		post:     func(key, kind string, silent bool) error { posted <- postedAlert{key, kind, silent}; return nil },
		dismiss:  func(key string) { dismissed <- key },
		clearAll: func() {},
	}
	if err := s.SyncChatAlerts(connection, false, "", prefs); err != nil {
		t.Fatal(err)
	}
	if err := s.Send(ctx, id, "check", rand.Text(), nil); err != nil {
		t.Fatal(err)
	}
	var notice postedAlert
	select {
	case notice = <-posted:
		if notice.kind != "approval" || notice.silent {
			t.Fatal("wrong delivery")
		}
	case <-ctx.Done():
		t.Fatal("no approval posted")
	}
	var activity mobile.ChatActivity
	for activity.Kind != "approval" {
		select {
		case activity = <-progress:
		case <-ctx.Done():
			t.Fatal("missing live approval")
		}
	}
	if activity.Key == notice.key {
		t.Fatal("progress shared a dismissible notification handle")
	}
	if target, err := s.ResolveChatAlert(ctx, connection, activity.Key); err != nil || target != id {
		t.Fatal("progress notification did not open the expected session", err)
	}
	s.alerts.clicked(notice.key)
	target, err := s.ResolveChatAlert(ctx, connection, s.TakeChatAlertClick())
	if err != nil || target != id {
		t.Fatal("tap did not resolve", err)
	}
	if err := s.SyncChatAlerts(connection, true, id, prefs); err != nil {
		t.Fatal(err)
	}
	select {
	case removed := <-dismissed:
		if removed != notice.key {
			t.Fatal("wrong group withdrawn")
		}
	case <-ctx.Done():
		t.Fatal("notification was not withdrawn")
	}
	if err := s.Watch(id, -1, connection); err != nil {
		t.Fatal(err)
	}
	select {
	case handle := <-received:
		if handle == "" || handle == notice.key {
			t.Fatal("notification identity leaked into approval")
		}
		if err := s.Respond(ctx, handle, "rejected", nil); err != nil {
			t.Fatal("could not decline from the conversation", err)
		}
	case <-ctx.Done():
		t.Fatal("opening the conversation lost the pending approval")
	}
}
