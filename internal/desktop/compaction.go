package desktop

import (
	"context"
	"errors"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote"
	"github.com/google/uuid"
)

type CompactionStatus struct {
	State   string `json:"state"`
	Message string `json:"message"`
	Pending bool   `json:"pending"`
}

type compactionFlight struct {
	target    *chatScope
	cancel    context.CancelFunc
	observing bool
	done      chan struct{}
	status    CompactionStatus
	err       error
}

func (s *Service) Compaction(ctx context.Context, id, scope, action string) (CompactionStatus, error) {
	c, target, err := s.chatTarget(id)
	if err != nil || target.key != scope || id == "" {
		return CompactionStatus{}, errDisconnected
	}
	switch action {
	case "start", "resume", "status", "cancel":
	default:
		return CompactionStatus{}, errors.New("dsh/unsupported-operation")
	}
	link := s.cloudLink()
	if target.ctx.Err() != nil {
		return CompactionStatus{}, errDisconnected
	}
	if c.IsSubagent(id) {
		return CompactionStatus{}, errors.New("dsh/command-unavailable")
	}
	session, cloud := link.RPC.(*remote.Session)
	if cloud && (!link.Live() || link.DeviceID == "" || link.HostID == "") {
		return CompactionStatus{}, errDisconnected
	}
	if !cloud || !session.SupportsCompaction() {
		return CompactionStatus{State: "unsupported"}, nil
	}
	// The peer ID binds the account server, local device, Host and its pinned
	// fingerprint. An identically named session on another peer is unrelated.
	return s.compaction.run(ctx, target, session, link.ID()+":"+id, action)
}

func (h *compactions) run(ctx context.Context, target *chatScope, session *remote.Session, key, action string) (CompactionStatus, error) {
	h.mu.Lock()
	if h.flights == nil {
		h.flights = make(map[string]*compactionFlight)
	}
	for {
		if err := staleCommand(ctx, target); err != nil {
			h.mu.Unlock()
			return CompactionStatus{}, err
		}
		prior := h.flights[key]
		// A new snapshot may supersede an observation immediately. Wait for
		// an old submit to record any receipt before recovering its ID.
		if prior == nil || prior.target != target && h.pending[key].OperationID != "" {
			break
		}
		if prior.target == target && action == "cancel" && prior.observing {
			prior.cancel()
			break
		}
		h.mu.Unlock()
		select {
		case <-prior.done:
			if prior.target == target {
				return prior.status, prior.err
			}
			h.mu.Lock()
		case <-target.ctx.Done():
			return CompactionStatus{}, errDisconnected
		case <-ctx.Done():
			return CompactionStatus{}, ctx.Err()
		}
	}
	ctx, cancel := commandContext(ctx, target)
	defer cancel()
	f := &compactionFlight{target: target, cancel: cancel, done: make(chan struct{})}
	h.flights[key] = f
	f.status, f.err = h.step(ctx, session, key, action, f)
	if target.ctx.Err() != nil {
		f.status, f.err = CompactionStatus{}, errDisconnected
	}
	if h.flights[key] == f {
		delete(h.flights, key)
	}
	close(f.done)
	h.mu.Unlock()
	return f.status, f.err
}

// Hold mu for each local transition, never over a network call.
func (h *compactions) step(ctx context.Context, session *remote.Session, key, action string, f *compactionFlight) (CompactionStatus, error) {
	if err := h.load(); err != nil {
		return CompactionStatus{}, err
	}
	if err := staleCommand(ctx, f.target); err != nil {
		return CompactionStatus{}, err
	}
	a, found := h.pending[key]
	if !found {
		if action != "start" {
			return CompactionStatus{State: "idle"}, nil
		}
		a = compactionAttempt{RequestID: uuid.NewString(), UpdatedAt: time.Now().UnixMilli(), State: "accepted"}
		h.pending[key] = a
		if err := h.save(); err != nil {
			delete(h.pending, key)
			return CompactionStatus{}, err
		}
	}
	unknown := CompactionStatus{State: "unconfirmed", Pending: true}
	if a.OperationID == "" {
		if !a.recoverable(time.Now()) {
			h.finish(key)
			return CompactionStatus{State: "interrupted"}, nil
		}
		if action == "status" || action == "cancel" {
			return unknown, nil
		}
		if err := staleCommand(ctx, f.target); err != nil {
			return CompactionStatus{}, err
		}
		h.mu.Unlock()
		reply, err := session.SubmitCompaction(ctx, f.target.id, a.RequestID)
		h.mu.Lock()
		if errors.Is(err, remote.ErrCompactionBusy) || errors.Is(err, remote.ErrCompactionRejected) {
			h.finish(key)
			if errors.Is(err, remote.ErrCompactionBusy) {
				return CompactionStatus{}, errors.New("dsh/command-busy")
			}
			return CompactionStatus{}, errors.New("dsh/command-rejected")
		}
		if err != nil {
			return unknown, nil
		}
		// Keep a received operation ID even if the vault has just locked.
		// In this process a failed write must never revert to submit.
		a.OperationID, a.State = reply.OperationID, reply.State
		h.pending[key] = a
		if h.save() != nil {
			h.unsaved = true
			return unknown, nil
		}
	}
	if err := staleCommand(ctx, f.target); err != nil {
		return CompactionStatus{}, err
	}
	stop := action == "cancel" && a.State != "cancelling"
	f.observing = !stop
	h.mu.Unlock()
	reply, err := session.InspectCompaction(ctx, f.target.id, a.OperationID, stop)
	h.mu.Lock()
	if f.target.ctx.Err() != nil {
		return CompactionStatus{}, errDisconnected
	}
	if h.flights[key] != f {
		return CompactionStatus{}, context.Canceled
	}
	if err != nil {
		return unknown, nil
	}
	switch reply.State {
	case "accepted", "running", "cancelling":
		if reply.State != a.State || h.unsaved {
			a.State = reply.State
			h.pending[key] = a
			if h.save() != nil {
				h.unsaved = true
				return unknown, nil
			}
		}
		if reply.State == "accepted" {
			reply.State = "running"
		}
		return CompactionStatus{State: reply.State, Pending: true}, nil
	default:
		h.finish(key)
		return CompactionStatus{State: reply.State, Message: reply.Message}, nil
	}
}
