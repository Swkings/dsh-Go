package desktop

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

type recoveryScope struct {
	view     *dsh.AutoResumeView
	revision string
	busy     bool
}

func (s *Service) WatchAutoResume(id string) error {
	key := "auto-resume:" + id
	return s.subscribe(key, false, func(c *dsh.Client, st *stream) error {
		target := &recoveryScope{}
		return c.WatchAutoResume(st.ctx, func(view *dsh.AutoResumeView) {
			s.mu.Lock()
			if st.ctx.Err() != nil {
				s.mu.Unlock()
				return
			}
			st.recovery = target
			target.view = view
			target.revision = rand.Text()
			frame := map[string]any{"view": view, "revision": target.revision}
			s.mu.Unlock()
			s.emit(key, frame)
		})
	}, func(err error) {
		s.emit(key, map[string]any{"done": true, "error": err != nil})
	})
}

func (s *Service) UnwatchAutoResume(id string) {
	s.detach("auto-resume:" + id)
}

func (s *Service) DecideAutoResume(ctx context.Context, id, revision string, decision dsh.AutoResumeDecision) error {
	s.mu.Lock()
	st := s.streams["auto-resume:"+id]
	c, err := s.activeLocked()
	if err != nil || st == nil || st.ctx.Err() != nil || st.recovery == nil {
		s.mu.Unlock()
		return errors.New("auto-resume/stale")
	}
	target := st.recovery
	if target.busy || target.revision != revision || target.view == nil || !target.view.Allows(decision) {
		s.mu.Unlock()
		return errors.New("auto-resume/stale")
	}
	// Consume the snapshot before dispatch. The next view can arrive before
	// this call returns, and a lost acknowledgement must not permit a replay.
	target.view = nil
	target.busy = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		target.busy = false
		s.mu.Unlock()
	}()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(st.ctx, cancel)
	defer stop()
	err = c.DecideAutoResume(ctx, decision)
	if err == nil {
		return nil
	}
	if dsh.EndpointAbsent(err, "sessionAutoResume/decide") {
		return errors.New("auto-resume/unsupported")
	}
	if _, ok := errors.AsType[*dsh.RemoteError](err); ok {
		return errors.New("auto-resume/refused")
	}
	if status, ok := errors.AsType[*dsh.HTTPError](err); ok && (status.Status == http.StatusForbidden || status.Status == http.StatusUnauthorized) {
		return errors.New("auto-resume/refused")
	}
	return errors.New("auto-resume/unconfirmed")
}
