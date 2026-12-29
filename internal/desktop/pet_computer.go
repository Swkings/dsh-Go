package desktop

import (
	"context"
	"crypto/rand"
	"strconv"
	"time"

	"github.com/Swkings/dsh-Go/internal/gateway"
	"github.com/Swkings/dsh-Go/internal/mobile"
)

// The floating window selects a saved computer. Only the foreground
// confirmation may replace the client after its drafts have been flushed.
type petComputer struct {
	ticket, id string
	generation uint64
	until      time.Time
}

func (s *Service) petComputers(ctx context.Context, req mobile.PetAskRequest) mobile.PetAskReply {
	stale := mobile.PetAskReply{Issue: "stale"}
	s.mu.Lock()
	o := s.petAsks.active
	if o == nil || o.key != req.Offer || o.dictating() || !s.petCurrentLocked(o) || ctx.Err() != nil {
		s.mu.Unlock()
		return stale
	}
	if req.Action == "chooseComputer" {
		if req.Index < 0 || req.Index >= len(o.computers) {
			s.mu.Unlock()
			return mobile.PetAskReply{Issue: "invalid"}
		}
		next := &petComputer{
			ticket: rand.Text(), id: o.computers[req.Index],
			generation: o.generation, until: time.Now().Add(time.Minute),
		}
		s.petAsks.active = nil
		s.petAsks.computer = next
		s.mu.Unlock()
		s.emit("pet:computer", map[string]any{
			"connection": strconv.FormatUint(next.generation, 10),
			"ticket":     next.ticket,
			"id":         next.id,
			"until":      next.until.UnixMilli(),
		})
		return mobile.PetAskReply{}
	}
	// Keep the order the user saw, even if the book changes before a tap.
	if o.computers != nil {
		s.mu.Unlock()
		return mobile.PetAskReply{Computers: o.computers}
	}
	s.mu.Unlock()

	// Never read secure storage merely for opening the question window.
	saved, err := s.SavedComputers()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.petCurrentLocked(o) || ctx.Err() != nil {
		return stale
	}
	if err != nil {
		return mobile.PetAskReply{Issue: "failed"}
	}
	current, _ := s.tunnel.(*gateway.Session)
	for _, item := range saved {
		if item.ID != "" && (current == nil || current.ComputerID != item.ID) {
			o.computers = append(o.computers, item.ID)
		}
	}
	return mobile.PetAskReply{Computers: o.computers}
}

func (s *Service) ConnectPetComputer(ctx context.Context, ticket, id string) (PairConnection, error) {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	s.mu.Lock()
	pick := s.petAsks.computer
	if pick == nil || pick.ticket != ticket || pick.id != id || pick.generation != s.connectionGeneration ||
		!time.Now().Before(pick.until) || ctx.Err() != nil {
		s.mu.Unlock()
		return PairConnection{}, errPairChanged
	}
	s.petAsks.computer = nil
	s.mu.Unlock()
	// Re-read the saved peer under switchMu. Never discover, pair or fall
	// back to the last authenticated computer if this one was forgotten.
	return s.connectSaved(ctx, id, false)
}
