package desktop

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

type alertProbe struct {
	listener chan func(dsh.ChatAlert)
	done     chan struct{}
}

func (p *alertProbe) WatchChatAlerts(ctx context.Context, send func(dsh.ChatAlert)) error {
	p.listener <- send
	<-ctx.Done()
	close(p.done)
	return ctx.Err()
}

type postedAlert struct {
	key, kind string
	silent    bool
}
type alertRecorder struct {
	a         *chatAlerts
	sent      []postedAlert
	withdrawn []string
	signals   []string
	cleared   int
	fail      bool
}

var allAlerts = ChatAlertPrefs{Enabled: true, Completed: true, Failed: true, Approval: true, Question: true}

func watchAlerts(t *testing.T, owner string, background bool) (*alertRecorder, func(dsh.ChatAlert)) {
	t.Helper()
	r := &alertRecorder{}
	a := newChatAlerts(func(event string, payload any) {
		if event == "chat:alert" {
			m := payload.(map[string]string)
			if m["connection"] != "1" {
				t.Error("wrong connection")
			}
			r.signals = append(r.signals, m["kind"])
		} else {
			r.signals = append(r.signals, event)
		}
	})
	r.a = a
	a.post = func(key, kind string, silent bool) error {
		if r.fail {
			return errors.New("blocked")
		}
		if len(key) != 64 || strings.Contains(key, "private") {
			t.Error("native click must be opaque")
		}
		r.sent = append(r.sent, postedAlert{key, kind, silent})
		return nil
	}
	a.dismiss = func(key string) { r.withdrawn = append(r.withdrawn, key) }
	a.clearAll = func() { r.cleared++ }
	p := &alertProbe{make(chan func(dsh.ChatAlert)), make(chan struct{})}
	if err := a.sync(p, "1", owner, !background, "root", allAlerts); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.stop(); <-p.done })
	return r, <-p.listener
}

func TestChatAlertPending(t *testing.T) {
	r, send := watchAlerts(t, "private-host", false)
	item := dsh.ChatAlert{Kind: "approval", SessionID: "private-child", RootID: "root", ID: "a", Request: "first"}
	send(item)
	send(item)
	second := item
	second.ID, second.Request, second.Kind = "b", "second", "question"
	send(second)
	if len(r.signals) != 0 || len(r.sent) != 0 {
		t.Fatal("viewed chat interrupted")
	}
	_ = r.a.sync(nil, "1", "", false, "", allAlerts)
	if len(r.sent) != 2 || r.sent[0].key == r.sent[1].key || r.sent[0].silent || r.sent[1].silent {
		t.Fatal(r.sent)
	}
	send(dsh.ChatAlert{Kind: "reset"})
	send(dsh.ChatAlert{Kind: "reset"})
	if len(r.withdrawn) != 2 {
		t.Fatal("reset left live notifications")
	}
	_ = r.a.sync(nil, "1", "", true, "other", allAlerts)
	_ = r.a.sync(nil, "1", "", false, "", allAlerts)
	if len(r.sent) != 2 {
		t.Fatal("stale replay")
	}
	item.Request = "new"
	send(item)
	if len(r.sent) != 3 || !r.sent[2].silent {
		t.Fatal("reconnected notification rang twice")
	}
	gone := item
	gone.Kind, gone.RootID, gone.Request = "gone", "", "first"
	send(gone)
	if len(r.withdrawn) != 2 {
		t.Fatal("withdrawn by old occurrence")
	}
	gone.Request = "new"
	send(gone)
	if len(r.withdrawn) != 3 || r.withdrawn[2] != r.sent[2].key {
		t.Fatal("child removal missed root")
	}
}

func TestChatAlertBannerLifecycle(t *testing.T) {
	r, send := watchAlerts(t, "host", false)
	event := dsh.ChatAlert{Kind: "completed", SessionID: "other", ID: "other@10"}
	send(event)
	send(event)
	if strings.Join(r.signals, ",") != "completed" {
		t.Fatal(r.signals)
	}
	_ = r.a.sync(nil, "1", "", false, "", allAlerts)
	if len(r.sent) != 1 || r.signals[1] != "gone" {
		t.Fatal("active banner did not migrate")
	}
	event.Kind, event.ID = "failed", "other@20"
	send(event)
	if len(r.sent) != 2 || len(r.withdrawn) != 1 || r.withdrawn[0] != r.sent[0].key {
		t.Fatal("prior turn not replaced")
	}
	_ = r.a.sync(nil, "1", "", true, "other", allAlerts)
	if len(r.withdrawn) != 2 {
		t.Fatal("viewed turn kept in shade")
	}
	event.Kind, event.ID = "stopped", "other@30"
	_ = r.a.sync(nil, "1", "", true, "root", allAlerts)
	send(event)
	s := &Service{alerts: r.a}
	for key := range r.a.current.items {
		s.CloseChatBanner("1", key)
	}
	_ = r.a.sync(nil, "1", "", false, "", allAlerts)
	if len(r.sent) != 2 {
		t.Fatal("dismissed banner migrated")
	}
}

func TestChatAlertLockTransition(t *testing.T) {
	for _, transition := range []string{"locked", "focused", "expired", "viewed"} {
		t.Run(transition, func(t *testing.T) {
			r, send := watchAlerts(t, "host", false)
			prefs := allAlerts
			prefs.Inactive = transition != "viewed"
			_ = r.a.sync(nil, "1", "", true, "root", prefs)
			send(dsh.ChatAlert{Kind: "completed", SessionID: "root", ID: "1"})
			_ = r.a.sync(nil, "1", "", true, "root", prefs)
			if len(r.signals)+len(r.sent) != 0 {
				t.Fatal("alerted before lock")
			}
			switch transition {
			case "focused":
				_ = r.a.sync(nil, "1", "", true, "root", allAlerts)
			case "expired":
				for _, item := range r.a.current.items {
					item.buffered = time.Now().Add(-4 * time.Second)
				}
			}
			_ = r.a.sync(nil, "1", "", false, "", allAlerts)
			_ = r.a.sync(nil, "1", "", false, "", allAlerts)
			if transition == "locked" {
				if len(r.sent) != 1 || r.sent[0].silent {
					t.Fatal(r.sent)
				}
			} else if len(r.sent) != 0 || len(r.a.current.items) != 0 {
				t.Fatal("stale terminal alert")
			}
		})
	}
}

func TestChatAlertDisableAndRetire(t *testing.T) {
	r, send := watchAlerts(t, "", true)
	p := allAlerts
	p.Failed, p.Approval = false, false
	_ = r.a.sync(nil, "1", "", false, "", p)
	send(dsh.ChatAlert{Kind: "stopped", SessionID: "one", ID: "one@1"})
	event := dsh.ChatAlert{Kind: "approval", SessionID: "one", ID: "a", Request: "local"}
	send(event)
	if len(r.sent) != 0 {
		t.Fatal("muted alert delivered")
	}
	_ = r.a.sync(nil, "1", "", false, "", allAlerts)
	if len(r.sent) != 1 || r.sent[0].kind != "approval" {
		t.Fatal("lost outstanding approval")
	}
	_ = r.a.sync(nil, "1", "", false, "", ChatAlertPrefs{})
	send(event)
	if r.cleared != 2 || len(r.sent) != 1 || r.a.current != nil {
		t.Fatal("retired observer emitted")
	}
}

func TestChatAlertPostError(t *testing.T) {
	r, send := watchAlerts(t, "", true)
	r.fail = true
	send(dsh.ChatAlert{Kind: "question", SessionID: "one", ID: "a", Request: "local"})
	if err := r.a.sync(nil, "1", "", true, "", allAlerts); err == nil {
		t.Fatal("background denial lost")
	}
	r.fail = false
	if err := r.a.sync(nil, "1", "", false, "", allAlerts); err != nil || len(r.sent) != 1 {
		t.Fatal("pending request not recovered")
	}
}

func TestChatAlertColdStartOffline(t *testing.T) {
	removed := 0
	a := &chatAlerts{clearAll: func() { removed++ }}
	s := &Service{alerts: a}
	a.clicked("tap")
	if s.TakeChatAlertClick() != "tap" || s.TakeChatAlertClick() != "" || removed != 1 {
		t.Fatal("cold cleanup must retain one tap")
	}
}

func TestChatAlertParent(t *testing.T) {
	rows := []dsh.Session{
		{SessionID: "child", Origin: "subagent", ParentSessionID: "parent"},
		{SessionID: "parent", Origin: "subagent", ParentSessionID: "root"},
		{SessionID: "root"},
	}
	key := alertDigest("host", "child") + alertDigest("child", "ask")
	if id := alertTarget(rows, "host", key); id != "root" {
		t.Fatal("late parent", id)
	}
	if id := alertTarget(rows[:2], "host", key); id != "" {
		t.Fatal("unknown parent", id)
	}
	rows[2].Internal = true
	if id := alertTarget(rows, "host", key); id != "" {
		t.Fatal("private parent", id)
	}
	rows[1].ParentSessionID = "child"
	if id := alertTarget(rows, "host", key); id != "" {
		t.Fatal("parent cycle", id)
	}
}

func TestChatAlertClickDuringDisconnect(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	s, _ := commandHost(t, func(ctx context.Context, method string, _ commandObject) commandObject {
		close(started)
		select {
		case <-ctx.Done():
		case <-release:
		}
		return commandObject{"ok": true, "value": commandObject{"items": []commandObject{{"sessionId": "root"}}}}
	})
	connection, _ := s.PromptConnection()
	r, _ := watchAlerts(t, "host", true)
	s.alerts = r.a
	s.alerts.current.connection = connection
	s.alerts.emit = func(string, any) {}
	result := make(chan error, 1)
	go func() {
		_, err := s.ResolveChatAlert(t.Context(), connection, alertDigest("host", "root")+alertDigest("root", "request"))
		result <- err
	}()
	<-started
	s.Disconnect()
	close(release)
	if err := <-result; !errors.Is(err, errDisconnected) {
		t.Fatal("stale route", err)
	}
}

func TestChatAlertClick(t *testing.T) {
	s, _ := commandHost(t, func(_ context.Context, method string, _ commandObject) commandObject {
		if method != "session/list" {
			t.Errorf("unexpected %s", method)
		}
		return commandObject{"ok": true, "value": commandObject{"items": []commandObject{{"sessionId": "root"}, {"sessionId": "child", "origin": "subagent"}}}}
	})
	connection, _ := s.PromptConnection()
	r, send := watchAlerts(t, "private-host", true)
	s.alerts = r.a
	s.alerts.current.connection = connection
	// This test uses a real service generation instead of the probe's label.
	s.alerts.emit = func(event string, _ any) { r.signals = append(r.signals, event) }
	send(dsh.ChatAlert{Kind: "completed", ID: "root@10", SessionID: "root"})
	key := r.sent[0].key
	s.alerts.clicked(key)
	if len(r.signals) != 0 || s.TakeChatAlertClick() != key || s.TakeChatAlertClick() != "" {
		t.Fatal("cold tap not delivered exactly once")
	}
	s.alerts.clicked(key)
	if len(r.signals) != 1 || r.signals[0] != "chat:alert-click" || s.TakeChatAlertClick() != key {
		t.Fatal("missed warm tap")
	}
	for _, test := range []struct{ key, want string }{{key, "root"}, {alertDigest("other-host", "root") + key[32:], ""}, {alertDigest("private-host", "child") + key[32:], ""}} {
		id, err := s.ResolveChatAlert(t.Context(), connection, test.key)
		if err != nil || id != test.want {
			t.Fatal(id, err)
		}
	}
	s.Disconnect()
	if _, err := s.ResolveChatAlert(t.Context(), connection, key); !errors.Is(err, errDisconnected) {
		t.Fatal("disconnected tap accepted")
	}
}
