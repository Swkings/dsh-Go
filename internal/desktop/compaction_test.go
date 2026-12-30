package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/remote"
	"github.com/Swkings/dsh-Go/internal/remote/wire"
	"github.com/Swkings/dsh-Go/internal/vault"
	"github.com/google/uuid"
)

type compactRPC func(context.Context, string, map[string]any) (any, error)

func (compactRPC) Close() error              { return nil }
func (compactRPC) Transport() string         { return "fixture" }
func (compactRPC) Events() <-chan wire.Event { return nil }
func (compactRPC) Done() <-chan struct{}     { return nil }

func (rpc compactRPC) Call(ctx context.Context, method string, args map[string]any) (any, error) {
	if method == "harness.transport.describe" {
		caps := []any{"harness.remote.v3"}
		if rpc != nil {
			caps = append(caps, "remote.compaction.async.v1")
		}
		return map[string]any{"capabilities": caps}, nil
	}
	return rpc(ctx, strings.TrimPrefix(method, "harness.remote.compaction."), args)
}

func compactPeer(t *testing.T, store vault.Store, cfg wire.Config, id string, rpc compactRPC) (*Service, string) {
	t.Helper()
	session, err := remote.Open(t.Context(), cfg, rpc)
	if err != nil {
		t.Fatal(err)
	}
	s := New(nil)
	s.client, s.cloudSession, s.compaction.store = &dsh.Client{}, session, store
	ctx, cancel := context.WithCancel(t.Context())
	st := &stream{ctx: ctx, cancel: cancel}
	s.streams["chat"] = st
	connection := watchConnection(t, s)
	t.Cleanup(func() { s.Unwatch(connection) })
	return s, s.updateChatScope(st, id, "snapshot")
}

func compactConfig() wire.Config {
	return wire.Config{HostID: "host", DeviceID: "phone", Server: "https://test.invalid", Fingerprint: "fixture"}
}

func compactReceipt(state string) map[string]any {
	return map[string]any{"sessionId": "chat", "operationId": "op", "state": state}
}

func compactRecord(t *testing.T, store *memoryStore) compactionAttempt {
	t.Helper()
	var rows map[string]compactionAttempt
	if json.Unmarshal(store.data, &rows) != nil || len(rows) != 1 {
		t.Fatal("expected one pending record")
	}
	for _, row := range rows {
		return row
	}
	panic("missing record")
}

func TestCompactionRecoveryWindow(t *testing.T) {
	now := time.Now()
	a := compactionAttempt{RequestID: uuid.NewString(), State: "accepted", UpdatedAt: now.UnixMilli()}
	if a.recoverable(now.Add(-time.Millisecond)) || !a.recoverable(now) || !a.recoverable(now.Add(120*time.Second)) ||
		a.recoverable(now.Add(120001*time.Millisecond)) {
		t.Fatal("incorrect recovery window")
	}
	a.OperationID = "old"
	if a.recoverable(now) {
		t.Fatal("operation ID treated as an unsubmitted attempt")
	}
	a.OperationID, a.State = "", "running"
	if a.recoverable(now) {
		t.Fatal("non-accepted attempt can be replayed")
	}
}

func TestCompactionResume(t *testing.T) {
	type obj = map[string]any
	store := new(memoryStore)
	cfg := compactConfig()
	ctx := t.Context()
	var first compactionAttempt
	var submits, checks int
	rpc := func(_ context.Context, method string, args obj) (any, error) {
		if len(args) != 2 || args["sessionId"] != "chat" {
			t.Fatal("incorrect compaction scope")
		}
		row := compactRecord(t, store)
		switch method {
		case "submit":
			submits++
			if row.OperationID != "" || row.State != "accepted" || uuid.Validate(row.RequestID) != nil ||
				row.RequestID != args["requestId"] || !row.recoverable(time.Now()) {
				t.Fatal("request was not recorded before submission")
			}
			if submits == 1 {
				first = row
				return nil, context.DeadlineExceeded
			}
			if submits != 2 || first != row {
				t.Fatal("replaced request ID or extended replay window")
			}
			return compactReceipt("accepted"), nil
		case "status":
			checks++
			if args["operationId"] != "op" || row.OperationID != "op" || row.RequestID != first.RequestID {
				t.Fatal("operation not persisted before polling")
			}
			if checks == 1 {
				return nil, context.DeadlineExceeded
			}
			if checks == 2 {
				return compactReceipt("running"), nil
			}
			if row.State != "cancelling" {
				t.Fatal("lost cancellation progress")
			}
			return compactReceipt("cancelled"), nil
		case "cancel":
			if args["operationId"] != "op" || row.State != "running" {
				t.Fatal("cancel targeted a different operation")
			}
			return compactReceipt("cancelling"), nil
		default:
			t.Fatal("unexpected call")
			return nil, nil
		}
	}
	for _, tc := range []struct {
		action, state string
		pending       bool
	}{
		{"resume", "idle", false},
		{"start", "unconfirmed", true},
		{"status", "unconfirmed", true},
		{"cancel", "unconfirmed", true},
		{"resume", "unconfirmed", true},
		{"resume", "running", true},
		{"cancel", "cancelling", true},
		{"status", "cancelled", false},
		{"resume", "idle", false},
	} {
		// Rebuild the service each time: recovery must not depend on JS state.
		s, scope := compactPeer(t, store, cfg, "chat", rpc)
		status, err := s.Compaction(ctx, "chat", scope, tc.action)
		if err != nil || status != (CompactionStatus{State: tc.state, Pending: tc.pending}) || tc.pending != (store.data != nil) {
			t.Fatalf("%s: expected %s, got %s (%v)", tc.action, tc.state, status.State, err)
		}
	}
	if submits != 2 || checks != 3 {
		t.Fatal("unexpected retry or missing status")
	}
}

func TestCompactionIsolation(t *testing.T) {
	store := new(memoryStore)
	ctx := t.Context()
	cfg := compactConfig()
	var submissions int
	lost := func(context.Context, string, map[string]any) (any, error) {
		submissions++
		return nil, errors.New("private transport detail")
	}
	s, scope := compactPeer(t, store, cfg, "chat", lost)
	if _, err := s.Compaction(ctx, "chat", "old", "start"); !errors.Is(err, errDisconnected) {
		t.Fatal("accepted stale scope")
	}
	if _, err := s.Compaction(ctx, "other", scope, "start"); !errors.Is(err, errDisconnected) {
		t.Fatal("accepted another chat")
	}
	if _, err := s.Compaction(ctx, "chat", scope, "commands/execute"); err == nil {
		t.Fatal("accepted unrecognized action")
	}
	if st, err := s.Compaction(ctx, "chat", scope, "start"); err != nil || st.State != "unconfirmed" || st.Message != "" {
		t.Fatal("unexpected error after lost response")
	}
	for _, field := range []string{"device", "host", "fingerprint", "server", "chat"} {
		other, id := cfg, "chat"
		switch field {
		case "device":
			other.DeviceID = "second"
		case "host":
			other.HostID = "second"
		case "fingerprint":
			other.Fingerprint = "reinstalled"
		case "server":
			other.Server = "https://other.invalid"
		case "chat":
			id = "different"
		}
		peer, current := compactPeer(t, store, other, id, lost)
		if st, err := peer.Compaction(ctx, id, current, "resume"); err != nil || st.State != "idle" {
			t.Fatal("crossed", field)
		}
	}
	var rows map[string]compactionAttempt
	if json.Unmarshal(store.data, &rows) != nil {
		t.Fatal("missing saved record")
	}
	for key, a := range rows {
		a.UpdatedAt = time.Now().UnixMilli() - 120001
		rows[key] = a
	}
	store.data, _ = json.Marshal(rows)
	s, scope = compactPeer(t, store, cfg, "chat", lost)
	st, err := s.Compaction(ctx, "chat", scope, "start")
	if err != nil || st.State != "interrupted" || submissions != 1 || store.data != nil {
		t.Fatal("expired submission replayed")
	}
}

func TestCompactionUnsupported(t *testing.T) {
	// No vault provided: the legacy and direct paths must never open it.
	s, scope := compactPeer(t, nil, compactConfig(), "chat", nil)
	for _, action := range []string{"start", "resume"} {
		if st, err := s.Compaction(t.Context(), "chat", scope, action); err != nil || st.State != "unsupported" {
			t.Fatal("unsupported Host did not allow ordinary commands")
		}
		s.cloudSession = nil
	}
}

func TestCompactionStorage(t *testing.T) {
	store := &memoryStore{locked: true}
	ctx := t.Context()
	var submits int
	s, scope := compactPeer(t, store, compactConfig(), "chat", func(_ context.Context, method string, args map[string]any) (any, error) {
		switch method {
		case "submit":
			submits++
			store.locked = true
			return compactReceipt("running"), nil
		case "status":
			if args["operationId"] != "op" {
				t.Fatal("lost operation ID after failed persistence")
			}
			return compactReceipt("running"), nil
		}
		t.Fatal("unexpected call")
		return nil, nil
	})
	if _, err := s.Compaction(ctx, "chat", scope, "start"); !errors.Is(err, errCompactionStorage) || submits != 0 {
		t.Fatal("submitted before persisting")
	}
	store.locked = false
	unknown := CompactionStatus{State: "unconfirmed", Pending: true}
	if st, err := s.Compaction(ctx, "chat", scope, "start"); err != nil || st != unknown || submits != 1 {
		t.Fatal("failed receipt write was reported as not submitted")
	}
	store.locked = false
	st, err := s.Compaction(ctx, "chat", scope, "resume")
	if err != nil || st.State != "running" || submits != 1 || compactRecord(t, store).OperationID != "op" {
		t.Fatal("failed to persist receipt on recovery")
	}
}

func TestCompactionRefusal(t *testing.T) {
	for _, tt := range []struct{ refusal, code string }{
		{"AGENT_BUSY", "dsh/command-busy"},
		{"PERMISSION_DENIED", "dsh/command-rejected"},
	} {
		store := new(memoryStore)
		s, scope := compactPeer(t, store, compactConfig(), "chat", func(context.Context, string, map[string]any) (any, error) {
			return nil, &wire.Error{Code: tt.refusal, Remote: true}
		})
		if _, err := s.Compaction(t.Context(), "chat", scope, "start"); err == nil || err.Error() != tt.code || store.data != nil {
			t.Fatal("explicit refusal left a resumable request")
		}
	}
}

func TestCompactionCancelSupersedes(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	store := new(memoryStore)
	var submits, checks atomic.Int32
	submitted, release, checking := make(chan struct{}), make(chan struct{}), make(chan struct{})
	s, scope := compactPeer(t, store, compactConfig(), "chat", func(r context.Context, method string, _ map[string]any) (any, error) {
		switch method {
		case "submit":
			if submits.Add(1) == 1 {
				close(submitted)
			}
			select {
			case <-release:
			case <-ctx.Done():
			}
			return compactReceipt("accepted"), nil
		case "status":
			if checks.Add(1) == 1 {
				close(checking)
				<-r.Done()
				// A late observation may complete while cancel is in flight.
				return compactReceipt("succeeded"), nil
			}
			return compactReceipt("cancelled"), nil
		case "cancel":
			return compactReceipt("cancelling"), nil
		}
		return nil, errors.New("unexpected call")
	})
	done := make(chan error, 1)
	go func() {
		_, err := s.Compaction(ctx, "chat", scope, "start")
		done <- err
	}()
	select {
	case <-submitted:
	case <-ctx.Done():
		t.Fatal("submission did not start")
	}
	duplicate, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	if _, err := s.Compaction(duplicate, "chat", scope, "start"); !errors.Is(err, context.DeadlineExceeded) || submits.Load() != 1 {
		t.Fatal("parallel submission did not join the first")
	}
	close(release)
	select {
	case <-checking:
	case <-ctx.Done():
		t.Fatal("missing first status check")
	}
	if st, err := s.Compaction(ctx, "chat", scope, "cancel"); err != nil || st.State != "cancelling" {
		t.Fatal("cancel did not supersede pending observation")
	}
	if err := <-done; !errors.Is(err, context.Canceled) || compactRecord(t, store).State != "cancelling" {
		t.Fatal("late status overwrote cancellation")
	}
	if st, err := s.Compaction(ctx, "chat", scope, "status"); err != nil || st.State != "cancelled" || store.data != nil {
		t.Fatal("missing terminal confirmation")
	}
}

func TestCompactionNewSnapshot(t *testing.T) {
	for _, blocked := range []string{"submit", "status"} {
		t.Run(blocked, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			store := new(memoryStore)
			var submits, checks atomic.Int32
			entered, release := make(chan struct{}), make(chan struct{})
			s, scope := compactPeer(t, store, compactConfig(), "chat", func(r context.Context, method string, _ map[string]any) (any, error) {
				if method == "submit" {
					if submits.Add(1) == 1 && blocked == "submit" {
						close(entered)
						<-r.Done()
						// A receipt concurrent with a disconnect still rules
						// out a future submit for this operation.
					}
					return compactReceipt("accepted"), nil
				}
				if method != "status" {
					t.Error("detaching a chat cancelled a Host operation")
				}
				if checks.Add(1) == 1 && blocked == "status" {
					close(entered)
					select {
					case <-release:
					case <-ctx.Done():
					}
					return compactReceipt("succeeded"), nil
				}
				return compactReceipt("running"), nil
			})
			old := make(chan error, 1)
			go func() {
				_, err := s.Compaction(ctx, "chat", scope, "start")
				old <- err
			}()
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("initial call not started")
			}
			next := s.updateChatScope(s.streams["chat"], "chat", "snapshot")
			st, err := s.Compaction(ctx, "chat", next, "resume")
			close(release)
			if !errors.Is(<-old, errDisconnected) || err != nil || st.State != "running" || submits.Load() != 1 || compactRecord(t, store).State != "running" {
				t.Fatal("lost receipt, replayed submission or applied late state")
			}
		})
	}
}

func TestCompactionOutcomes(t *testing.T) {
	for _, state := range []string{"succeeded", "failed", "interrupted", "unconfirmed"} {
		store := new(memoryStore)
		s, scope := compactPeer(t, store, compactConfig(), "chat", func(_ context.Context, method string, _ map[string]any) (any, error) {
			if method == "submit" {
				return compactReceipt("accepted"), nil
			}
			reply := compactReceipt(state)
			reply["message"] = "complete"
			return reply, nil
		})
		expected := CompactionStatus{State: state}
		if state == "succeeded" || state == "failed" {
			expected.Message = "complete"
		}
		if got, err := s.Compaction(t.Context(), "chat", scope, "start"); err != nil || got != expected || store.data != nil {
			t.Fatal("Host outcome left a pending record", state)
		}
	}
}
