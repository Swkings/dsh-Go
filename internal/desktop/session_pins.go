package desktop

import (
	"context"
	"errors"
)

var errPinSelection = errors.New("dsh/pin-selection-invalid")

func (s *Service) SetSessionsPinned(ctx context.Context, connection string, ids []string, pinned bool) (int, error) {
	client := s.clientForConnection(connection)
	if client == nil {
		return 0, errDisconnected
	}
	if len(ids) == 0 {
		return 0, errPinSelection
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !validChatChoice(id) || seen[id] {
			return 0, errPinSelection
		}
		seen[id] = true
	}
	confirmed := client.SetSessionsPinned(ctx, ids, pinned)
	if client != s.clientForConnection(connection) {
		return 0, errDisconnected
	}
	return confirmed, nil
}
