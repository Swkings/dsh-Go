package desktop

import (
	"context"
	"strconv"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/mobile"
)

// The panel closes as soon as the host accepts a send. Its short-lived
// preview is a separate, single-use read bound to that exact prompt.
type petPreview struct {
	key, id, requestID string
	cancel             context.CancelFunc
	until              time.Time
}

// Called under Service.mu on host replacement, a new panel or dismissal.
func (s *petAskState) clearPreview() {
	if p := s.preview; p != nil && p.cancel != nil {
		p.cancel()
	}
	s.preview = nil
}

func (s *Service) readPetPreview(ctx context.Context, req mobile.PetAskRequest) mobile.PetAskReply {
	state := &s.petAsks
	stale := mobile.PetAskReply{Issue: "stale"}
	s.mu.Lock()
	p := state.preview
	if p == nil || p.key != req.Offer {
		s.mu.Unlock()
		return stale
	}
	switch req.Action {
	case "dismissPreview":
		state.clearPreview()
		s.mu.Unlock()
		return mobile.PetAskReply{}
	case "openPreview":
		// The window can outlive its host. Resolve the target here and
		// let the WebView check the same generation again after resume.
		if !time.Now().Before(p.until) || ctx.Err() != nil {
			s.mu.Unlock()
			return stale
		}
		state.clearPreview()
		connection := strconv.FormatUint(s.connectionGeneration, 10)
		s.mu.Unlock()
		s.emit("pet:open", map[string]string{"connection": connection, "sessionID": p.id})
		return mobile.PetAskReply{}
	}
	if p.cancel != nil || !p.until.IsZero() {
		s.mu.Unlock()
		return stale
	}
	c, err := s.activeLocked()
	if err != nil {
		state.clearPreview()
		s.mu.Unlock()
		return stale
	}
	// A host may accept a queued prompt without ever logging a matching
	// receipt. Bound the passive read, not the host's task.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	p.cancel = cancel
	s.mu.Unlock()
	defer cancel()

	text, err := c.PetReply(ctx, p.id, p.requestID)
	preview := dsh.PetPreview(text)
	s.mu.Lock()
	defer s.mu.Unlock()
	if state.preview != p {
		return stale
	}
	if err != nil || ctx.Err() != nil {
		state.preview = nil
		return stale
	}
	if preview == "" {
		state.preview = nil
		return mobile.PetAskReply{}
	}
	p.cancel = nil
	p.until = time.Now().Add(30 * time.Second)
	return mobile.PetAskReply{Reply: preview}
}
