package dsh_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

// The existing approval fixture ends the turn before any provider or tool
// runs. No open conversation or session/follow subscription is required.
func TestChatAlertsEngine(t *testing.T) {
	base, secret := startApprovalEngine(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	c, err := dsh.Login(ctx, base, secret)
	if err != nil {
		t.Fatal("isolated login failed")
	}
	defer c.Close()
	alerts := make(chan dsh.ChatAlert, 8)
	done := make(chan error, 1)
	go func() { done <- c.WatchChatAlerts(ctx, func(a dsh.ChatAlert) { alerts <- a }) }()
	sidebar, stop := context.WithCancel(ctx)
	defer stop()
	ready := make(chan struct{}, 1)
	listing := make(chan error, 1)
	go func() {
		listing <- c.WatchSessions(sidebar, func(e dsh.Event) {
			if e.Type == "ready" {
				ready <- struct{}{}
			}
		})
	}()
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("mux not ready")
	}
	stop()
	if !errors.Is(<-listing, context.Canceled) {
		t.Fatal("sidebar remained open")
	}
	id, err := c.Create(ctx, "", "")
	if err != nil {
		t.Fatal("isolated create failed")
	}
	if err := c.Prompt(ctx, id, "check", "f3ad52ca-d030-4fd5-b627-32fc8ab16775"); err != nil {
		t.Fatal("isolated prompt failed")
	}
	next := func() dsh.ChatAlert {
		t.Helper()
		select {
		case a := <-alerts:
			if a.SessionID != id || a.RootID != "" || a.ID == "" {
				t.Fatal("wrong alert identity")
			}
			return a
		case <-done:
			t.Fatal("alert stream closed early")
		case <-ctx.Done():
			t.Fatal("missing background alert")
		}
		return dsh.ChatAlert{}
	}
	request := next()
	if request.Kind != "approval" || request.Request == "" || request.Request == request.ID {
		t.Fatal("missing approval occurrence")
	}
	if err := c.Respond(ctx, request.Request, "rejected", nil); err != nil {
		t.Fatal("could not reject test request")
	}
	request.Kind = "gone"
	if next() != request {
		t.Fatal("approval was not withdrawn")
	}
	end := next()
	if end.Kind != "failed" || !strings.HasPrefix(end.ID, id+"@") || end.Request != "" {
		t.Fatalf("unexpected terminal status %q", end.Kind)
	}
	cancel()
	if !errors.Is(<-done, context.Canceled) {
		t.Fatal("watch did not shut down")
	}
}
