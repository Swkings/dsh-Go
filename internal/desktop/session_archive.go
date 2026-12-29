package desktop

import (
	"context"
	"errors"
)

var errArchiveSelection = errors.New("dsh/archive-selection-invalid")

func (s *Service) ArchiveSessions(ctx context.Context, connection, scope string, ids []string) ([]string, error) {
	client := s.clientForConnection(connection)
	if client == nil {
		return nil, errDisconnected
	}
	if scope == "" || len(ids) == 0 {
		return nil, errArchiveSelection
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !validChatChoice(id) || seen[id] {
			return nil, errArchiveSelection
		}
		seen[id] = true
	}
	confirmed, err := client.ArchiveSessions(ctx, scope, ids)
	if err != nil || client != s.clientForConnection(connection) {
		return nil, errDisconnected
	}
	return confirmed, nil
}
