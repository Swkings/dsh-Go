package desktop

import "context"

func (s *Service) CanDelete(ctx context.Context, connection string) (bool, error) {
	c := s.clientForConnection(connection)
	if c == nil {
		return false, errDisconnected
	}
	allowed, err := c.CanDelete(ctx)
	if c != s.clientForConnection(connection) {
		return false, errDisconnected
	}
	return allowed, err
}

// A session deletion uses direct HTTP. A reconnect of the same client's
// event stream can re-probe support without inheriting another Host's consent.
func (s *Service) Delete(ctx context.Context, connection, id string) (string, error) {
	c := s.clientForConnection(connection)
	if c == nil {
		return "", errDisconnected
	}
	if !validChatChoice(id) {
		return "inventory-changed", nil
	}
	outcome := c.DeleteListed(ctx, id)
	if c != s.clientForConnection(connection) {
		return "", errDisconnected
	}
	return outcome, nil
}
