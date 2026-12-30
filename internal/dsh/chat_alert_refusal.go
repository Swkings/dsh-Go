package dsh

import (
	"context"
	"errors"

	"github.com/Swkings/dsh-Go/internal/remote"
)

// Only pre-admission errors establish that no turn will follow. A transport
// failure, response overflow or internal error can follow a successful enqueue.
func refusedPrompt(code string, request, details object) bool {
	if details["sessionId"] != nil && details["sessionId"] != str(request["sessionId"]) ||
		details["requestId"] != nil && details["requestId"] != str(request["requestId"]) ||
		details["endpoint"] != nil && details["endpoint"] != "session/prompt" {
		return false
	}
	switch code {
	case "session/agent-busy", "session/attachment-invalid", "session/model-unavailable",
		"session/not-found", "session/writer-held", "session/migration-required",
		"gateway/bad-request", "gateway/arguments-invalid", "gateway/invocation-unavailable",
		"gateway/forbidden", "remote-access/denied", "permission/denied":
		return true
	}
	return false
}

func promptRefusal(err error) bool {
	if decision, ok := errors.AsType[*RemoteError](err); ok {
		return decision.promptRefused
	}
	if refusal, ok := errors.AsType[*remote.Refused](err); ok {
		return refusal.Endpoint == "session/prompt"
	}
	if status, ok := errors.AsType[*HTTPError](err); ok {
		switch status.Status {
		case 401, 403, 404, 415:
			return true
		}
	}
	return false
}

// ReportPromptRefusal is only for interactive composer submissions. Voice
// calls and the pet have separate error delivery. Never dial to report a failure.
func (c *Client) ReportPromptRefusal(ctx context.Context, id, requestID string, err error) {
	if ctx.Err() != nil || c.life.Err() != nil || !promptRefusal(err) {
		return
	}
	c.mu.Lock()
	m := c.mux
	c.mu.Unlock()
	if m != nil {
		m.alertEdge(alertEdge{kind: "refused", row: alertSummary{id: id}, requestID: requestID})
	}
}
