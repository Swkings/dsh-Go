package desktop

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

// Capture the end of this turn before requesting cancellation. It may end
// before the HTTP acknowledgment and another may start immediately.
type turnSignal struct {
	mu  sync.Mutex
	end chan struct{}
}

func (t *turnSignal) Store(running bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if running && t.end == nil {
		t.end = make(chan struct{})
	} else if !running && t.end != nil {
		close(t.end)
		t.end = nil
	}
}

func (t *turnSignal) done() <-chan struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.end
}

func (t *turnSignal) Load() bool { return t.done() != nil }

func (s *Service) SendDuringTurn(ctx context.Context, id, scope, mode, text, requestID string, images []dsh.Image, receipts []string) (string, error) {
	c, target, err := s.chatTarget(id)
	if err != nil || target.key != scope {
		return "", errDisconnected
	}
	if mode != "steer" && mode != "queue" && mode != "interrupt" && mode != "idle" {
		return "", errors.New("session/invalid-send-mode")
	}
	if !target.write.TryLock() {
		return "", errors.New("session/inbox-busy")
	}
	defer target.write.Unlock()
	send, err := c.PreparePrompt(id, text, requestID, images, receipts)
	if err != nil {
		return "", err
	}
	ctx, cancel := commandContext(ctx, target)
	defer cancel()
	if err := staleCommand(ctx, target); err != nil {
		return "", err
	}
	// A card reply is tied to the last answer. A turn or queued prompt
	// arriving while its preview was open makes that answer stale.
	if mode == "idle" {
		if target.running.Load() {
			return "", errors.New("session/inbox-busy")
		}
		inbox, readErr := c.SessionInbox(ctx, id)
		if err := staleCommand(ctx, target); err != nil {
			return "", err
		}
		if readErr != nil {
			return "", publicFailure(readErr)
		}
		if !inbox.Supported || len(inbox.Items) != 0 {
			return "", errors.New("session/inbox-busy")
		}
	}
	end := target.running.done()
	if end == nil {
		mode = "queue"
	} else if mode == "idle" {
		return "", errors.New("session/inbox-busy")
	} else if mode == "interrupt" {
		mode = interruptDelivery(ctx, end, func() error { return c.Cancel(ctx, id) })
		if err := staleCommand(ctx, target); err != nil {
			return "", err
		}
	}
	if err := send(ctx, mode); err != nil {
		if target.ctx.Err() != nil {
			return "", errDisconnected
		}
		c.ReportPromptRefusal(ctx, id, requestID, err)
		return "", publicFailure(err)
	}
	return mode, nil
}

func interruptDelivery(ctx context.Context, end <-chan struct{}, stop func() error) string {
	// Cancel acknowledges the request, not the turn ending. A follow-up
	// admitted while the inbox is unwinding can otherwise lose its wakeup.
	timeout := time.NewTimer(10 * time.Second)
	defer timeout.Stop()
	if stop() != nil {
		return "steer"
	}
	select {
	case <-end:
	case <-timeout.C:
	case <-ctx.Done():
	}
	return "queue"
}
