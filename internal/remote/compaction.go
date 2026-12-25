package remote

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote/wire"
)

type Compaction struct {
	OperationID string `json:"operationId"`
	State       string `json:"state"`
	Message     string `json:"message"`
}

var (
	ErrCompactionBusy         = errors.New("remote/compaction-busy")
	ErrCompactionRejected     = errors.New("remote/compaction-rejected")
	ErrCompactionDisconnected = errClosed
	ErrCompactionRequired     = errors.New("dsh/compact-remote-unsupported")
)

func (s *Session) SupportsCompaction() bool {
	return s.HasDSH && s.Has("remote.compaction.async.v1")
}

// A receipt identifies an operation, not a command in the transcript. Only
// status or cancel can confirm its outcome, even for a repeated request ID.
func (s *Session) SubmitCompaction(ctx context.Context, id, requestID string) (Compaction, error) {
	reply, err := s.compaction(ctx, "submit", object{"sessionId": id, "requestId": requestID})
	if err != nil {
		return Compaction{}, err
	}
	op := str(reply["operationId"])
	if op == "" || (reply["sessionId"] != nil && reply["sessionId"] != id) ||
		(reply["requestId"] != nil && reply["requestId"] != requestID) {
		return Compaction{}, errProtocol
	}
	state := str(reply["state"])
	if state != "running" && state != "cancelling" {
		state = "accepted"
	}
	return Compaction{OperationID: op, State: state}, nil
}

func (s *Session) InspectCompaction(ctx context.Context, id, operationID string, cancel bool) (Compaction, error) {
	method := "status"
	if cancel {
		method = "cancel"
	}
	reply, err := s.compaction(ctx, method, object{"sessionId": id, "operationId": operationID})
	if err != nil {
		return Compaction{}, err
	}
	if reply["sessionId"] != id || reply["operationId"] != operationID {
		return Compaction{}, errProtocol
	}
	result := Compaction{OperationID: operationID, State: str(reply["state"])}
	message, ok := reply["message"].(string)
	if !ok && reply["message"] != nil {
		return Compaction{}, errProtocol
	}
	switch result.State {
	case "accepted", "running", "cancelling", "cancelled", "unconfirmed", "interrupted":
	case "succeeded", "failed":
		result.Message = strings.TrimSpace(message)
	default:
		return Compaction{}, errProtocol
	}
	return result, nil
}

func (s *Session) compaction(ctx context.Context, method string, params object) (object, error) {
	if !s.SupportsCompaction() {
		return nil, ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	reply, err := s.Call(ctx, "harness.remote.compaction."+method, params)
	if err == nil {
		return obj(reply), nil
	}
	// Only an explicit submit refusal rules out an operation on the Host.
	if e, ok := errors.AsType[*wire.Error](err); ok && e.Remote && method == "submit" {
		switch e.Code {
		case "AGENT_BUSY":
			return nil, ErrCompactionBusy
		case "FEATURE_NOT_SUPPORTED", "METHOD_NOT_ALLOWED", "METHOD_NOT_FOUND", "INVALID_MESSAGE",
			"PERMISSION_DENIED", "SESSION_NOT_FOUND", "UNSUPPORTED":
			return nil, ErrCompactionRejected
		}
	}
	select {
	case <-s.Done():
		return nil, ErrCompactionDisconnected
	default:
		return nil, err
	}
}
