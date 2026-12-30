package desktop

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestSpeechGeneration(t *testing.T) {
	base, token := testengine.Start(t)
	ctx := t.Context()
	s := New(nil)
	defer s.ServiceShutdown()
	login := base + "/?token=" + url.QueryEscape(token)
	if _, err := s.Connect(ctx, login); err != nil {
		t.Fatal(err)
	}
	target, err := s.SpeechCatalog(ctx)
	if err != nil || target.Host == "" || strings.Contains(target.Host, token) {
		t.Fatal("unsafe speech target", err)
	}
	if _, err := s.Connect(ctx, login); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SpeechTranscribe(ctx, target.Generation, "test", "host-local", "auto", ""); !errors.Is(err, dsh.ErrSpeechChanged) {
		t.Fatal("stale audio accepted", err)
	}
	for _, err := range []error{
		s.SpeechPrepare(ctx, target.Generation, "test", ""),
		s.SpeechCancelPreparation(ctx, target.Generation, "test"),
		s.SpeechConfigure(ctx, target.Generation, "test", "auto"),
		s.SpeechFollow(ctx, target.Generation),
	} {
		if !errors.Is(err, dsh.ErrSpeechChanged) {
			t.Fatal("stale target accepted", err)
		}
	}
}

func TestSpeechErrorPrivacy(t *testing.T) {
	for _, err := range []error{
		&dsh.RemoteError{Code: "speech/transcription-failed", Message: "private request echo"},
		&dsh.RemoteError{Code: "private code", Message: "private error"},
		errors.New("private network details"),
	} {
		if strings.Contains(speechError(err).Error(), "private") {
			t.Fatal("raw speech error surfaced")
		}
	}
}

func TestSpeechCreateWorkspace(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	s := New(nil)
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal("isolated connection failed")
	}
	client, generation, err := s.clientConnection()
	if err != nil {
		t.Fatal(err)
	}
	type row = map[string]any
	dir := t.TempDir()
	view, err := client.Call(ctx, "workspace/create", row{"request": row{"path": dir}})
	if err != nil {
		t.Fatal("workspace creation failed")
	}
	workspace := view.(row)["workspace"].(row)["workspaceId"].(string)
	if _, err := s.SpeechCreate(ctx, "previous", workspace); !errors.Is(err, dsh.ErrSpeechChanged) {
		t.Fatal("accepted stale speech target")
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if id, err := s.SpeechCreate(canceled, generation, workspace); id != "" || err == nil || err.Error() != "speech/interrupted" {
		t.Fatal("accepted canceled call")
	}
	if id, err := s.SpeechCreate(ctx, generation, "removed"); id != "" || err == nil || err.Error() != "speech/request-failed" {
		t.Fatal("fell back to another directory or exposed a Host diagnostic")
	}
	id, err := s.SpeechCreate(ctx, generation, workspace)
	if err != nil || id == "" {
		t.Fatal("voice session creation failed", err)
	}
	rows, err := s.Sessions(ctx)
	if err != nil || len(rows) != 1 || rows[0].SessionID != id || rows[0].Cwd != dir {
		t.Fatal("voice session not in the confirmed workspace")
	}
}

func TestSpeechSendScope(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	events := make(chan dsh.Event, 64)
	s := New(func(topic string, value any) {
		if topic == "chat" {
			select {
			case events <- value.(dsh.Event):
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal(err)
	}
	target, err := s.SpeechCatalog(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SpeechCreate(ctx, "previous", ""); !errors.Is(err, dsh.ErrSpeechChanged) {
		t.Fatal("created a session on a stale host")
	}
	id, err := s.SpeechCreate(ctx, target.Generation, "")
	if err != nil {
		t.Fatal(err)
	}
	if sessions, err := s.Sessions(ctx); err != nil || len(sessions) != 1 || sessions[0].SessionID != id {
		t.Fatal("expected one new voice conversation")
	}
	wait := func(kind string) dsh.Event {
		t.Helper()
		for {
			select {
			case e := <-events:
				if e.Type == kind && e.SessionID == id {
					return e
				}
			case <-ctx.Done():
				t.Fatal("missing chat event", kind)
			}
		}
	}
	watch := func() string {
		if err := s.Watch(id, -1, watchConnection(t, s)); err != nil {
			t.Fatal(err)
		}
		return wait("snapshot").Scope
	}
	stale := watch()
	scope := watch()
	send := func(generation, id, scope string) error {
		return s.SpeechSend(ctx, generation, id, scope, "stale", "43535930-d7ac-4882-a754-d938441db3b6")
	}
	for _, err := range []error{send("previous", id, scope), send(target.Generation, id, stale), send(target.Generation, "other", scope)} {
		if !errors.Is(err, dsh.ErrSpeechChanged) {
			t.Fatal("stale voice session accepted")
		}
	}
	const request = "5561a30e-d92d-4cb2-9154-d014f3296042"
	if err := s.SpeechSend(ctx, target.Generation, id, scope, "confirmed", request); err != nil {
		t.Fatal(err)
	}
	if msg := wait("append").Message; msg == nil || msg.RequestID != request || msg.Role != "user" || msg.Text != "confirmed" {
		t.Fatal("incorrect voice turn receipt")
	}
	s.Unwatch(watchConnection(t, s))
	if !errors.Is(send(target.Generation, id, scope), dsh.ErrSpeechChanged) {
		t.Fatal("accepted detached recording")
	}
}
