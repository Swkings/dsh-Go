package remote

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote/wire"
)

type compactionProbe struct {
	*fixture
	timeout time.Duration
}

func (p *compactionProbe) Call(ctx context.Context, method string, params object) (any, error) {
	end, _ := ctx.Deadline()
	p.timeout = time.Until(end)
	return p.fixture.Call(ctx, method, params)
}

func TestCompactionRouting(t *testing.T) {
	for _, tc := range []struct {
		capability string
		dsh, async bool
	}{
		{"remote.history.compact.v1", true, false},
		{"remote.compaction.async.v1", false, false},
		{"remote.compaction.async.v1", true, true},
	} {
		_, f := setup("")
		f.respond = func(method string, params object) (any, error) {
			switch method {
			case "harness.transport.describe":
				return object{"capabilities": []any{"harness.remote.v3", tc.capability}, "hasDsh": tc.dsh}, nil
			case "remote.history.configure":
				return params, nil
			default:
				t.Fatal("unexpected negotiation", method)
				return nil, nil
			}
		}
		probe := &compactionProbe{fixture: f}
		s, err := Open(t.Context(), wire.Config{}, probe)
		if err != nil || s.SupportsCompaction() != tc.async {
			t.Fatal("wrong compaction capability")
		}
		f.calls = nil
		if !tc.async {
			_, submit := s.SubmitCompaction(t.Context(), "S", "r")
			_, status := s.InspectCompaction(t.Context(), "S", "op", false)
			if submit != ErrUnsupported || status != ErrUnsupported || len(f.calls) != 0 {
				t.Fatal("used async RPC without capability")
			}
		}
		if !tc.dsh {
			continue
		}
		for line, duration := range map[string]time.Duration{
			" /compact\n": 30 * time.Minute, "/compact now": 30 * time.Minute,
			"/compact\targument": 30 * time.Minute, "/compact-other": 65 * time.Second,
		} {
			f.calls = nil
			f.respond = func(method string, params object) (any, error) {
				if method != "harness.remote.call" || params["endpoint"] != "commands/execute" ||
					obj(obj(params["payload"])["args"])["line"] != line {
					t.Fatal("changed ordinary command")
				}
				return object{"ok": true}, nil
			}
			reply, err := s.Invoke(t.Context(), "commands/execute", object{"line": line})
			if tc.async && line == " /compact\n" {
				if err != ErrCompactionRequired || len(f.calls) != 0 {
					t.Fatal("sent ordinary RPC for an asynchronous compact")
				}
				continue
			}
			if err != nil || reply["ok"] != true || len(f.calls) != 1 || probe.timeout > duration || probe.timeout < duration-time.Second {
				t.Fatal("ordinary command routing or timeout", line)
			}
		}
	}
}

func TestCompactionTransferDeadline(t *testing.T) {
	s, f := setup("harness.remote.transfer.v1 remote.compaction.async.v1")
	s.HasDSH = true
	probe := &compactionProbe{fixture: f}
	s.connection = probe
	var commits int
	f.respond = func(method string, _ object) (any, error) {
		if method == transferRPC+"commit" {
			commits++
			if probe.timeout > 30*time.Minute || probe.timeout < 29*time.Minute {
				t.Fatal("truncated compact timeout on transfer commit")
			}
			return nil, context.DeadlineExceeded
		}
		return nil, nil
	}
	_, err := s.Invoke(t.Context(), "commands/execute", object{"line": "/compact " + strings.Repeat("x", directLimit)})
	if err != context.DeadlineExceeded || commits != 1 {
		t.Fatal("lost or replayed a command with large arguments")
	}
}

func TestCompactionProtocol(t *testing.T) {
	s, f := setup("remote.compaction.async.v1")
	s.HasDSH = true
	probe := &compactionProbe{fixture: f}
	s.connection = probe
	status := object{"sessionId": "S", "operationId": "op"}
	for _, step := range []struct {
		method         string
		params, reply  object
		state, message string
	}{
		{"submit", object{"sessionId": "S", "requestId": "r"}, object{"operationId": "op"}, "accepted", ""},
		{"status", status, object{"state": "running"}, "running", ""},
		{"cancel", status, object{"state": "cancelling"}, "cancelling", ""},
		{"status", status, object{"state": "cancelled"}, "cancelled", ""},
		{"status", status, object{"state": "succeeded", "message": " done  "}, "succeeded", "done"},
		{"status", status, object{"state": "failed", "message": " fail "}, "failed", "fail"},
		{"status", status, object{"state": "unconfirmed", "message": "ignored"}, "unconfirmed", ""},
		{"status", status, object{"state": "interrupted"}, "interrupted", ""},
	} {
		f.calls = nil
		f.respond = func(method string, params object) (any, error) {
			if method != "harness.remote.compaction."+step.method || !maps.Equal(params, step.params) {
				t.Fatal("wrong compaction method or payload")
			}
			if step.method != "submit" {
				maps.Copy(step.reply, status)
			}
			return step.reply, nil
		}
		var result Compaction
		var err error
		if step.method == "submit" {
			result, err = s.SubmitCompaction(t.Context(), "S", "r")
		} else {
			result, err = s.InspectCompaction(t.Context(), "S", "op", step.method == "cancel")
		}
		if err != nil || result != (Compaction{"op", step.state, step.message}) || len(f.calls) != 1 ||
			probe.timeout > 35*time.Second || probe.timeout < 34*time.Second {
			t.Fatal("wrong compaction result or extra RPC", step.method, step.state)
		}
	}
}

func TestCompactionInvalidReply(t *testing.T) {
	s, f := setup("remote.compaction.async.v1")
	s.HasDSH = true
	for _, reply := range []object{
		nil, {"operationId": ""}, {"operationId": 7},
		{"operationId": "op", "requestId": "other"}, {"operationId": "op", "sessionId": "other"},
	} {
		f.respond = func(string, object) (any, error) { return reply, nil }
		if _, err := s.SubmitCompaction(t.Context(), "S", "r"); err != errProtocol {
			t.Fatal("accepted invalid receipt")
		}
	}
	f.respond = func(string, object) (any, error) { return object{"operationId": "op", "state": "future-state"}, nil }
	if result, err := s.SubmitCompaction(t.Context(), "S", "r"); err != nil || result != (Compaction{"op", "accepted", ""}) {
		t.Fatal("discarded valid operation ID")
	}
	for _, reply := range []object{
		nil, {"operationId": "op", "state": "succeeded"},
		{"sessionId": "S", "operationId": "other", "state": "succeeded"},
		{"sessionId": "other", "operationId": "op", "state": "failed"},
		{"sessionId": "S", "operationId": "op", "state": "done"},
		{"sessionId": "S", "operationId": "op", "state": "succeeded", "message": 1},
	} {
		f.respond = func(string, object) (any, error) { return reply, nil }
		for _, cancel := range []bool{true, false} {
			if _, err := s.InspectCompaction(t.Context(), "S", "op", cancel); err != errProtocol {
				t.Fatal("accepted mismatched or malformed result")
			}
		}
	}
}

func TestCompactionRefusal(t *testing.T) {
	s, f := setup("remote.compaction.async.v1")
	s.HasDSH = true
	for _, code := range []string{"AGENT_BUSY", "FEATURE_NOT_SUPPORTED", "METHOD_NOT_ALLOWED", "METHOD_NOT_FOUND",
		"INVALID_MESSAGE", "PERMISSION_DENIED", "SESSION_NOT_FOUND", "UNSUPPORTED"} {
		refusal := &wire.Error{Remote: true, Code: code}
		f.respond = func(string, object) (any, error) { return nil, refusal }
		want := ErrCompactionRejected
		if code == "AGENT_BUSY" {
			want = ErrCompactionBusy
		}
		if _, err := s.SubmitCompaction(t.Context(), "S", "r"); err != want {
			t.Fatal("missed explicit refusal", code)
		}
		if _, err := s.InspectCompaction(t.Context(), "S", "op", true); err != refusal {
			t.Fatal("cancel erased an accepted operation")
		}
	}
	for _, failure := range []error{context.DeadlineExceeded, errors.New("AGENT_BUSY"), &wire.Error{Code: "INVALID_MESSAGE"},
		&wire.Error{Code: "RPC_TIMEOUT", Remote: true, Retryable: true}, &wire.Error{Code: "CONNECTION_FAILED", Remote: true}} {
		f.calls = nil
		f.respond = func(string, object) (any, error) { return nil, failure }
		if _, err := s.SubmitCompaction(t.Context(), "S", "r"); err != failure || len(f.calls) != 1 {
			t.Fatal("retried or classified uncertain submission as refused")
		}
	}
	f.calls = nil
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.SubmitCompaction(ctx, "S", "r"); !errors.Is(err, context.Canceled) || len(f.calls) != 0 {
		t.Fatal("sent cancelled submission")
	}
	f.respond = func(string, object) (any, error) { f.Close(); return nil, &wire.Error{Code: "CONNECTION_FAILED"} }
	if _, err := s.SubmitCompaction(t.Context(), "S", "r"); err != ErrCompactionDisconnected {
		t.Fatal("lost disconnect")
	}
	if _, err := s.InspectCompaction(t.Context(), "S", "op", false); err != ErrCompactionDisconnected || len(f.calls) != 1 {
		t.Fatal("used a closed session")
	}
}
