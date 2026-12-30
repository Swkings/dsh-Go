package desktop

import (
	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/mobile"
	"testing"
)

func TestChatActivityRouting(t *testing.T) {
	r, send := watchAlerts(t, "host", false)
	var seen []mobile.ChatActivity
	r.a.live = func(next mobile.ChatActivity) error { seen = append(seen, next); return nil }
	status := func(enabled bool) {
		prefs := allAlerts
		prefs.Live = enabled
		if err := r.a.sync(nil, "1", "", true, "root", prefs); err != nil {
			t.Fatal(err)
		}
	}
	edge := func(kind, id string, since int64) { send(dsh.ChatAlert{Kind: kind, SessionID: id, Since: since}) }
	check := func(count int, kind, root string, since int64, extra int) {
		t.Helper()
		if len(seen) != count {
			t.Fatalf("activity count %d, want %d", len(seen), count)
		}
		expected := mobile.ChatActivity{}
		if kind != "" {
			expected = mobile.ChatActivity{Kind: kind, Key: alertDigest("host", root) + alertDigest("live", root), Since: since, Extra: extra}
		}
		if seen[count-1] != expected {
			t.Fatalf("wrong activity: %+v", seen[count-1])
		}
	}
	edge("running", "root", 10)
	if len(seen) != 0 || len(r.signals) != 0 {
		t.Fatal("disabled progress created a notice")
	}
	status(true)
	if !<-r.a.current.progress {
		t.Fatal("newer preference lost behind initial disabled value")
	}
	edge("running", "root", 0)
	check(1, "running", "root", 10, 0)
	edge("running", "two", 20)
	check(2, "running", "two", 20, 1)
	ask := dsh.ChatAlert{Kind: "approval", SessionID: "child", RootID: "two", ID: "a", Request: "one"}
	send(ask)
	send(ask)
	check(3, "approval", "two", 20, 1)
	ask.Kind, ask.ID = "question", "b"
	send(ask)
	check(3, "approval", "two", 20, 1)
	ask.Kind, ask.ID = "gone", "a"
	send(ask)
	check(4, "question", "two", 20, 1)
	ask.ID = "b"
	send(ask)
	check(5, "running", "two", 20, 1)
	edge("idle", "root", 0)
	check(6, "running", "two", 20, 0)
	status(false)
	check(7, "", "", 0, 0)
	status(true)
	check(8, "running", "two", 20, 0)
	send(dsh.ChatAlert{Kind: "reset"})
	check(9, "", "", 0, 0)
	edge("idle", "two", 0)
	check(9, "", "", 0, 0)
}

func TestChatActivityForeground(t *testing.T) {
	r, send := watchAlerts(t, "host", false)
	var seen []mobile.ChatActivity
	r.a.live = func(next mobile.ChatActivity) error { seen = append(seen, next); return nil }
	p := allAlerts
	p.Live, p.Question = true, false
	_ = r.a.sync(nil, "1", "", false, "", p)
	send(dsh.ChatAlert{Kind: "question", SessionID: "root", ID: "q", Request: "ask"})
	if len(seen) != 1 || seen[0].Kind != "question" || len(r.sent) != 0 {
		t.Fatal("the independent progress switch was ignored")
	}
	_ = r.a.sync(nil, "1", "", true, "root", p)
	_ = r.a.sync(nil, "1", "", true, "root", p)
	if len(seen) != 2 || seen[0] != seen[1] {
		t.Fatal("must refresh progress once on resume")
	}
	p.RefreshLive = true
	_ = r.a.sync(nil, "1", "", true, "root", p)
	if len(seen) != 3 || seen[0] != seen[2] {
		t.Fatal("grant without a visibility transition must also refresh")
	}
	before := r.cleared
	_ = r.a.sync(nil, "1", "", true, "root", ChatAlertPrefs{})
	send(dsh.ChatAlert{Kind: "running", SessionID: "two"})
	if r.cleared != before+1 || len(seen) != 3 {
		t.Fatal("stale progress after stop")
	}
}
