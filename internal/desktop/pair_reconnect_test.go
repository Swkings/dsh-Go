package desktop

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/gateway"
)

func TestReconnectPairEngine(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	s, link := pairFixture(t, ctx)
	book := new(memoryStore)
	s.computers, s.drafts.store = book, new(memoryStore)
	first, err := s.ConnectPair(ctx, link, "Laptop", "", true)
	if err != nil || !first.DSH || first.PairTarget == "" {
		t.Fatal("missing saved connection", err)
	}
	old := s.tunnel.(*gateway.Session)
	if _, err := s.ReconnectPair(ctx, first.PairTarget); !errors.Is(err, errPairChanged) {
		t.Fatal("live connection was replaced")
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	if err := s.WatchPair(stopped, first.PairTarget); !errors.Is(err, context.Canceled) {
		t.Fatal("watch ignored cancellation")
	}
	id, err := s.Create(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal("create session", err)
	}
	page, err := s.LoadDrafts()
	draft := DraftText{ID: id, Text: "unsent"}
	if err != nil || s.SaveDrafts(page.Scope, []DraftText{draft}) != nil {
		t.Fatal("save draft")
	}

	checkDocument := sharedReconnectFixture(t, s, id)
	ended := make(chan error, 1)
	go func() { ended <- s.WatchPair(ctx, first.PairTarget) }()
	old.Close()
	if err := <-ended; err != nil {
		t.Fatal("watch did not see closed gateway", err)
	}
	saved := book.data
	book.data = nil
	if _, err := s.ReconnectPair(ctx, first.PairTarget); err == nil || err.Error() != "gateway/not-paired" {
		t.Fatal("reconnect fell back to the cached identity")
	}
	book.data = saved
	s.identity = gateway.Identity{}
	next, err := s.ReconnectPair(ctx, first.PairTarget)
	if err != nil || !next.DSH || next.PairTarget == "" || next.PairTarget == first.PairTarget {
		t.Fatal("failed to establish a new gateway session", err)
	}
	checkDocument()
	if _, err := old.Login(ctx); err == nil {
		t.Fatal("old gateway still worked")
	}
	if _, err := s.Agent(ctx, "paired", map[string]any{"id": first.PairTarget, "op": "permission"}); !errors.Is(err, errPairChanged) {
		t.Fatal("stale approval reached the new connection")
	}
	if rows, err := s.Sessions(ctx); err != nil || len(rows) != 1 || rows[0].SessionID != id {
		t.Fatal("lost or duplicated original session", err)
	}
	if fresh, err := s.LoadDrafts(); err != nil || fresh.Scope == page.Scope || len(fresh.Texts) != 1 || fresh.Texts[0] != draft {
		t.Fatal("draft did not survive scope rotation", err)
	}
	if err := s.SaveDrafts(page.Scope, nil); !errors.Is(err, errDisconnected) {
		t.Fatal("old draft scope accepted")
	}

	if state, err := s.Engine(ctx, "stop"); err != nil || state.Running {
		t.Fatal("stop isolated DSH", err)
	}
	s.tunnel.Close()
	if _, err := s.ReconnectPair(ctx, first.PairTarget); !errors.Is(err, errPairChanged) {
		t.Fatal("stale target reconnected a different session")
	}
	if _, err := s.ReconnectPair(ctx, next.PairTarget); !errors.Is(err, gateway.ErrDSHOffline) {
		t.Fatal("lost the chat target when only the gateway recovered", err)
	}
	if state, err := s.Engine(ctx, ""); err != nil || state.Running {
		t.Fatal("reconnect must not start DSH", err)
	}
	if retained, err := s.LoadDrafts(); err != nil || retained.Scope == "" || len(retained.Texts) != 1 || retained.Texts[0] != draft {
		t.Fatal("lost the draft after failed reconnect", err)
	}
	if state, err := s.Engine(ctx, "start"); err != nil || !state.Running {
		t.Fatal("restart isolated DSH", err)
	}
	recovered, err := s.ReconnectPair(ctx, next.PairTarget)
	if err != nil || !recovered.DSH || recovered.PairTarget == next.PairTarget {
		t.Fatal("cannot retry the same target after DSH starts", err)
	}
	if state, err := s.Engine(ctx, "stop"); err != nil || state.Running {
		t.Fatal("stop isolated DSH", err)
	}
	agent, err := s.ConnectSaved(ctx, old.ComputerID, false)
	if err != nil || agent.DSH || agent.PairTarget == "" {
		t.Fatal("agent-only login failed", err)
	}
	if len(s.sharedFiles) != 0 {
		t.Fatal("fresh login inherited a previous chat document")
	}
	s.tunnel.Close()
	offline, err := s.ReconnectPair(ctx, agent.PairTarget)
	if err != nil || offline.DSH || offline.PairTarget == "" || offline.PairTarget == agent.PairTarget {
		t.Fatal("agent-only reconnect failed", err)
	}
	if _, err := s.Sessions(ctx); !errors.Is(err, errDisconnected) {
		t.Fatal("session API accepted offline DSH")
	}
	if _, err := s.Agent(ctx, "paired", map[string]any{"id": offline.PairTarget, "op": "list", "args": map[string]any{"mode": "fast"}}); err != nil {
		t.Fatal("paired agent unavailable", err)
	}
	if state, err := s.Engine(ctx, ""); err != nil || state.Running {
		t.Fatal("reconnect must not start DSH", err)
	}
	go func() { ended <- s.WatchPair(ctx, offline.PairTarget) }()
	s.Disconnect()
	if err := <-ended; err != nil {
		t.Fatal("watch did not stop on disconnect", err)
	}
	if _, err := s.ReconnectPair(ctx, offline.PairTarget); !errors.Is(err, errPairChanged) {
		t.Fatal("reconnect after explicit disconnect")
	}
}
