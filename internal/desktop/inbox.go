package desktop

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

// A reconnect can produce a new baseline under the very same session ID.
// Invalidate both outstanding reads and any actions from the previous UI.
type chatScope struct {
	id, key      string
	artifactBase string
	ctx          context.Context
	cancel       context.CancelFunc
	ownPrompt    *int64
	write        sync.Mutex
	continuation continuationState
	running      turnSignal
	notice       timelineNotice
}

func (s *Service) updateChatScope(st *stream, id, kind string, cwd ...string) string {
	if kind != "snapshot" && kind != "reset" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if st.chat != nil {
		st.chat.cancel()
		st.chat = nil
	}
	if kind == "snapshot" && st.ctx.Err() == nil {
		ctx, cancel := context.WithCancel(st.ctx)
		st.chat = &chatScope{id: id, key: rand.Text(), ctx: ctx, cancel: cancel}
		if len(cwd) > 0 {
			st.chat.artifactBase = cwd[0]
		}
		return st.chat.key
	}
	return ""
}

func (s *Service) chatTarget(id string) (*dsh.Client, *chatScope, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.streams["chat"]
	if st == nil || st.chat == nil || st.chat.id != id || st.chat.ctx.Err() != nil {
		return nil, nil, errDisconnected
	}
	c, err := s.activeLocked()
	return c, st.chat, err
}

func (s *Service) SessionInbox(ctx context.Context, id string) (dsh.Inbox, error) {
	c, target, err := s.chatTarget(id)
	if err != nil {
		return dsh.Inbox{}, err
	}
	return target.run(ctx, func(ctx context.Context) (dsh.Inbox, error) { return c.SessionInbox(ctx, id) })
}

func (s *Service) UpdateInbox(ctx context.Context, id, scope, itemID, revision, action, text string) (dsh.Inbox, error) {
	c, target, err := s.chatTarget(id)
	if err != nil || target.key != scope {
		return dsh.Inbox{}, errDisconnected
	}
	if !target.write.TryLock() {
		return dsh.Inbox{}, errors.New("session/inbox-busy")
	}
	defer target.write.Unlock()
	return target.run(ctx, func(ctx context.Context) (dsh.Inbox, error) {
		return c.UpdateInbox(ctx, id, itemID, revision, action, text)
	})
}

func (target *chatScope) run(ctx context.Context, call func(context.Context) (dsh.Inbox, error)) (dsh.Inbox, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(target.ctx, cancel)
	defer stop()
	inbox, err := call(ctx)
	if target.ctx.Err() != nil {
		return dsh.Inbox{}, errDisconnected
	}
	inbox.Scope = target.key
	return inbox, publicFailure(err)
}
