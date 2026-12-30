package desktop

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

// No provider is configured. A failed local turn still has an authoritative
// user/message receipt, including the real fork marker and sequence offset.
func TestReplyVersionsEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	events := make(chan dsh.Event, 128)
	updates := make(chan string, 16)
	s := New(func(name string, data any) {
		switch name {
		case "chat":
			select {
			case events <- data.(dsh.Event):
			case <-ctx.Done():
			}
		case "reply-versions":
			select {
			case updates <- data.(map[string]string)["connection"]:
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	s.drafts.store = &memoryStore{}
	connect := func() string {
		t.Helper()
		if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
			t.Fatal("connection failed")
		}
		connection, err := s.PromptConnection()
		if err != nil {
			t.Fatal(err)
		}
		return connection
	}
	conn := connect()
	read := func() ReplyIndex {
		t.Helper()
		index, err := s.ReplyVersions(conn)
		if err != nil || index.Unsaved {
			t.Fatal("version read failed", err)
		}
		return index
	}
	next := func(id, kind string) dsh.Event {
		t.Helper()
		for {
			select {
			case <-ctx.Done():
				t.Fatal("timed out waiting for", kind)
			case event := <-events:
				if event.SessionID != id {
					continue
				}
				if event.Type == "disconnected" {
					t.Fatal("session disconnected")
				}
				if event.Type == kind {
					return event
				}
			}
		}
	}
	watch := func(id string) dsh.Event {
		t.Helper()
		if err := s.Watch(id, -1, watchConnection(t, s)); err != nil {
			t.Fatal(err)
		}
		return next(id, "snapshot")
	}
	send := func(id, request string) int64 {
		t.Helper()
		if s.Send(ctx, id, "local fixture", request, nil) != nil {
			t.Fatal("isolated prompt refused")
		}
		var seq int64 = -1
		for {
			msg := next(id, "append").Message
			if msg.Role == "user" && msg.RequestID == request {
				seq = msg.Seq
			}
			if msg.Role == "system" && seq >= 0 {
				return seq
			}
		}
	}
	parent, err := s.Create(ctx, "", "")
	if err != nil {
		t.Fatal("creation failed")
	}
	scope := watch(parent).Scope
	send(parent, "1dea8c9d-c739-40c2-a193-dd69ff4c8501")
	prompt := send(parent, "1dea8c9d-c739-40c2-a193-dd69ff4c8502")
	child, err := s.ForkPrompt(ctx, parent, scope, prompt, true)
	if err != nil || child.SessionID == "" {
		t.Fatal("branch failed", err)
	}
	select {
	case updated := <-updates:
		if updated != conn {
			t.Fatal("invalid update scope")
		}
	case <-ctx.Done():
		t.Fatal("missing index change")
	}
	first := read()
	if len(first.Forks) != 1 || first.Forks[0].ChildPromptSeq != nil || !first.Forks[0].Edited || first.Forks[0].ParentPromptSeq != prompt {
		t.Fatal("a pending edit was bound before sending")
	}
	watch(child.SessionID)
	if read().Forks[0].ChildPromptSeq != nil {
		t.Fatal("inherited prompt taken for the resend")
	}
	seq := send(child.SessionID, "1dea8c9d-c739-40c2-a193-dd69ff4c8503")
	verify := func() {
		t.Helper()
		idx := read()
		if len(idx.Forks) != 1 || len(idx.Recent) == 0 || idx.Recent[len(idx.Recent)-1] != child.SessionID {
			t.Fatal("missing selected branch")
		}
		fork := idx.Forks[0]
		if fork.ParentSessionID != parent || fork.ChildSessionID != child.SessionID || fork.ChildPromptSeq == nil || *fork.ChildPromptSeq != seq || first.Forks[0].ChildPromptSeq != nil {
			t.Fatal("wrong or mutated receipt")
		}
	}
	verify()
	s.Disconnect()
	conn = connect()
	verify()
	reopened := watch(child.SessionID)
	if reopened.OwnForkPrompt == nil || *reopened.OwnForkPrompt != seq {
		t.Fatal("snapshot did not recover the actual resend")
	}
	verify()
}
