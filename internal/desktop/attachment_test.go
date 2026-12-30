package desktop

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/remote"
	"github.com/Swkings/dsh-Go/internal/remote/wire"
	"github.com/Swkings/dsh-Go/internal/remote/wire/wiretest"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestAttachmentInterruptedLookup(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	entered := make(chan struct{})
	disconnected := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: "fixture"})
			http.Redirect(w, r, "/test", http.StatusSeeOther)
		case "/api/session/page":
			io.Copy(io.Discard, r.Body)
			close(entered)
			select {
			case <-r.Context().Done():
				close(disconnected)
			case <-ctx.Done():
			}
		default:
			t.Error("fetched a detached resource")
		}
	}))
	defer server.Close()
	c, err := dsh.Login(ctx, server.URL, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	s := New(nil)
	defer s.ServiceShutdown()
	s.replace(c, nil, "")
	st := &stream{ctx: ctx, cancel: cancel}
	s.streams["chat"] = st
	scope := s.updateChatScope(st, "s", "snapshot")
	done := make(chan error, 1)
	go func() {
		_, err := s.PreviewAttachment(ctx, "s", scope, 1, 0)
		done <- err
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("lookup never started")
	}
	s.updateChatScope(st, "s", "reset")
	if err := <-done; !errors.Is(err, errDisconnected) {
		t.Fatal("detached lookup accepted", err)
	}
	// Client cancellation can finish before the server observes the closed
	// socket. ServiceShutdown cancels the fixture deadline too.
	select {
	case <-disconnected:
	case <-ctx.Done():
		t.Fatal("lookup continued after disconnection")
	}
}

// Reuse the original client's tiny PNG. Only an empty throwaway profile receives
// the prompt. Its durable receipt is available without configuring any provider.
func TestAttachmentEngine(t *testing.T) {
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAQAAAAECAYAAACp8Z5+AAAAEklEQVR4nGPwTt/yHxkzkC4AAAPnJlH/osXzAAAAAElFTkSuQmCC"
	picture := dsh.Image{Data: png, MediaType: "image/png", Name: "dot.png"}
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	c, err := dsh.Login(ctx, base, token)
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan dsh.Event, 64)
	s := New(func(name string, v any) {
		if name == "chat" {
			select {
			case events <- v.(dsh.Event):
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	s.replace(c, nil, "")
	id, err := s.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	wait := func(kind string) dsh.Event {
		t.Helper()
		for {
			select {
			case event := <-events:
				if event.Type == "disconnected" {
					t.Fatal("lost attachment follow")
				}
				if event.Type == kind && event.SessionID == id {
					return event
				}
			case <-ctx.Done():
				t.Fatal("timeout waiting for", kind)
			}
		}
	}
	if err = s.Watch(id, -1, watchConnection(t, s)); err != nil {
		t.Fatal(err)
	}
	scope := wait("snapshot").Scope
	if err = s.Send(ctx, id, "text", "39a47119-7fb9-4c0d-a989-a0e3f84f23e4", []dsh.Image{picture}); err != nil {
		t.Fatal(err)
	}
	msg := wait("append").Message
	if msg == nil || msg.Role != "user" || msg.Text != "text" || len(msg.Attachments) != 1 || msg.Attachments[0].Name != picture.Name {
		t.Fatal("prompt text and image metadata diverged")
	}
	verify := func(target string) {
		t.Helper()
		got, err := s.PreviewAttachment(ctx, id, target, msg.Seq, 0)
		if err != nil || got != picture {
			t.Fatal("image not read back verbatim", err)
		}
	}
	verify(scope)
	if _, err = s.PreviewAttachment(ctx, id, scope, msg.Seq, 1); err == nil {
		t.Fatal("accepted invalid image index")
	}
	if _, err = s.PreviewAttachment(ctx, "other", scope, msg.Seq, 0); !errors.Is(err, errDisconnected) {
		t.Fatal("accepted different chat")
	}
	if err = s.Cancel(ctx, id); err != nil {
		t.Fatal(err)
	}
	s.Unwatch(watchConnection(t, s))
	if _, err = s.PreviewAttachment(ctx, id, scope, msg.Seq, 0); !errors.Is(err, errDisconnected) {
		t.Fatal("accepted detached preview")
	}

	// Re-open the same history via the real Node HostTunnel. A scope from
	// the former direct connection must fail, even with identical message IDs.
	host := wiretest.Start(t, base, token, true)
	conn, err := wire.Dial(ctx, host.Config)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	session, err := remote.Open(ctx, host.Config, conn)
	if err != nil {
		t.Fatal(err)
	}
	peer, err := dsh.WithTunnel(ctx, session)
	if err != nil {
		session.Close()
		t.Fatal(err)
	}
	s.replace(peer, session, "")
	if err = s.Watch(id, -1, watchConnection(t, s)); err != nil {
		t.Fatal(err)
	}
	fresh := wait("snapshot")
	if len(fresh.Messages) == 0 || len(fresh.Messages[0].Attachments) != 1 || fresh.Messages[0].Attachments[0] != msg.Attachments[0] {
		t.Fatal("lost attachment in historical snapshot")
	}
	if _, err = s.PreviewAttachment(ctx, id, scope, msg.Seq, 0); !errors.Is(err, errDisconnected) {
		t.Fatal("accepted prior connection")
	}
	verify(fresh.Scope)
}
