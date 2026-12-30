package desktop

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func TestCancelTurnScope(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	type object = commandObject
	entered, retired := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	s, st := commandHost(t, func(request context.Context, method string, args object) object {
		if method != "session/cancel" || !reflect.DeepEqual(args, object{"request": object{"sessionId": "main"}}) {
			t.Error("unexpected stop target or queue mutation")
		}
		switch calls.Add(1) {
		case 1:
			close(entered)
			select {
			case <-request.Done():
				close(retired)
			case <-ctx.Done():
			}
		case 2:
			return object{"ok": false, "error": object{"code": "session/agent-busy", "message": "internal detail"}}
		}
		return object{"ok": true}
	})
	key := st.chat.key
	if err := s.CancelTurn(ctx, "main", key); err != nil || calls.Load() != 0 {
		t.Fatal("stopped an idle session")
	}
	st.chat.running.Store(true)
	if err := s.CancelTurn(ctx, "other", key); !errors.Is(err, errDisconnected) {
		t.Fatal("accepted another session")
	}
	if err := s.CancelTurn(ctx, "main", "stale"); !errors.Is(err, errDisconnected) || calls.Load() != 0 {
		t.Fatal("accepted an old snapshot")
	}
	done := make(chan error, 1)
	go func() { done <- s.CancelTurn(ctx, "main", key) }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("no stop request")
	}
	// Reconnect to an identically named session before its old stop returns.
	next := s.updateChatScope(st, "main", "snapshot")
	st.chat.running.Store(true)
	if err := s.CancelTurn(ctx, "main", key); !errors.Is(err, errDisconnected) {
		t.Fatal("reused a retired scope")
	}
	if err := s.CancelTurn(ctx, "main", next); err == nil || err.Error() != "session/agent-busy" {
		t.Fatal("did not return the current Host's stable error")
	}
	if err := <-done; !errors.Is(err, errDisconnected) {
		t.Fatal("accepted stale completion", err)
	}
	select {
	case <-retired:
	case <-ctx.Done():
		t.Fatal("did not release the retired request")
	}
	if err := s.CancelTurn(ctx, "main", next); err != nil || calls.Load() != 3 {
		t.Fatal("could not retry the current stop after a refusal", err)
	}
}
