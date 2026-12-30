package desktop

import (
	"context"
	"errors"
	"testing"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func TestInboxWatchLifetime(t *testing.T) {
	s := New(nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	st := &stream{ctx: ctx, cancel: cancel}
	s.streams["chat"] = st
	s.updateChatScope(st, "same", "snapshot")
	old := st.chat
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := old.run(t.Context(), func(ctx context.Context) (dsh.Inbox, error) {
			close(started)
			<-ctx.Done()
			return dsh.Inbox{}, ctx.Err()
		})
		done <- err
	}()
	<-started
	s.updateChatScope(st, "same", "reset")
	if err := <-done; !errors.Is(err, errDisconnected) {
		t.Fatal("read not cancelled", err)
	}
	s.updateChatScope(st, "same", "snapshot")
	if old.key == st.chat.key {
		t.Fatal("reused scope")
	}
	s.client = &dsh.Client{}
	if _, err := s.UpdateInbox(ctx, "same", old.key, "item", "rev", "remove", ""); err != errDisconnected {
		t.Fatal("accepted stale scope")
	}
	if _, err := s.TranslationLimits(ctx, "same", old.key); err != errDisconnected {
		t.Fatal("accepted translation probe from stale scope")
	}
	if _, err := s.TranslateReasoning(ctx, "same", old.key, "bing", "zh", "old"); err != errDisconnected {
		t.Fatal("accepted translation from stale scope")
	}
	if _, err := s.ForkPrompt(ctx, "same", old.key, 7, false); err != errDisconnected {
		t.Fatal("accepted fork from stale scope")
	}
	if _, err := s.SessionInbox(ctx, "different"); err != errDisconnected {
		t.Fatal("wrong session")
	}
	st.chat.write.Lock()
	if _, err := s.UpdateInbox(ctx, "same", st.chat.key, "item", "rev", "remove", ""); err == nil || err.Error() != "session/inbox-busy" {
		t.Fatal("duplicate mutation accepted")
	}
	st.chat.write.Unlock()
	s.Unwatch(watchConnection(t, s))
	if st.chat.ctx.Err() == nil {
		t.Fatal("detached scope survived")
	}
}
