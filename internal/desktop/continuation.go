package desktop

import (
	"context"
	"errors"
	"sync"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

type continuationState struct {
	mu       sync.Mutex
	offer    *dsh.Continuation
	consumed *int64
}

func (state *continuationState) replace(next *dsh.Continuation) (*dsh.Continuation, bool) {
	state.mu.Lock()
	defer state.mu.Unlock()
	if next != nil && state.consumed != nil && next.Seq == *state.consumed {
		next = nil
	}
	changed := state.offer != nil || next != nil
	state.offer = next
	return next, changed
}

// Control can publish a new object for the same failed turn while a prompt
// is in flight. Retire the sequence, not just the originally observed pointer.
func (state *continuationState) retire(seq int64) {
	state.mu.Lock()
	defer state.mu.Unlock()
	state.consumed = &seq
	if state.offer != nil && state.offer.Seq == seq {
		state.offer = nil
	}
}

func (s *Service) watchPanels(c *dsh.Client, id, scope string) {
	_, target, err := s.chatTarget(id)
	if err != nil || target.key != scope {
		return
	}
	state := &target.continuation
	shown := false
	go c.WatchPanels(target.ctx, id, func(offer *dsh.Continuation) {
		offer, changed := state.replace(offer)
		if target.ctx.Err() != nil || !changed {
			return
		}
		event := dsh.Event{Type: "continuation", SessionID: id, Scope: scope}
		if offer != nil {
			event.Continuation = &offer.Seq
		}
		s.emit("chat", event)
	}, func(view map[string]any) {
		if target.ctx.Err() != nil || !shown && view == nil {
			return
		}
		shown = view != nil
		s.emit("chat", dsh.Event{Type: "timeline", SessionID: id, Scope: scope, Timeline: view, TimelineEditable: c.CanEditTimeline() && !c.IsSubagent(id)})
	}, func(usage map[string]int64) {
		if target.ctx.Err() == nil {
			s.emit("chat", dsh.Event{Type: "usage", SessionID: id, Scope: scope, Usage: usage})
		}
	})
}

func (s *Service) ContinueConversation(ctx context.Context, id, scope string, seq int64) error {
	_, target, err := s.chatTarget(id)
	if err != nil || target.key != scope {
		return errDisconnected
	}
	if !target.write.TryLock() {
		return errors.New("session/continuation-busy")
	}
	defer target.write.Unlock()
	state := &target.continuation
	state.mu.Lock()
	offer := state.offer
	state.mu.Unlock()
	if offer == nil || offer.Seq != seq {
		return dsh.ErrContinuationExpired
	}
	err = offer.Continue(ctx)
	if _, refused := errors.AsType[*dsh.RemoteError](err); !refused {
		state.retire(seq)
	}
	return publicFailure(err)
}
