package desktop

import (
	"context"
	"errors"
)

var errUnarchive = errors.New("dsh/unarchive-unverified")

func (s *Service) UnarchiveSession(ctx context.Context, connection, id string) error {
	client := s.clientForConnection(connection)
	if client == nil {
		return errDisconnected
	}
	if !validChatChoice(id) {
		return errUnarchive
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	value, err := client.Call(ctx, "workspace/unarchiveSession", map[string]any{"request": map[string]any{"sessionId": id}})
	if client != s.clientForConnection(connection) {
		return errDisconnected
	}
	// The Host returns the complete archive set, even for an idempotent restore.
	result, _ := value.(map[string]any)
	archived, ok := result["archivedSessionIds"].([]any)
	if err != nil || !ok {
		return errUnarchive
	}
	for _, item := range archived {
		if remaining, ok := item.(string); !ok || remaining == "" || remaining == id {
			return errUnarchive
		}
	}
	return nil
}
