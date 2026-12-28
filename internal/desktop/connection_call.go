package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

// A draft or settings form can outlive a connection. Pin its generation
// even when the replacement Host happens to use the same IDs.
func (s *Service) clientForConnection(connection string) *dsh.Client {
	c, generation, err := s.clientConnection()
	if err != nil || generation != connection {
		return nil
	}
	return c
}

// Never resolve the active Host again halfway through a settings mutation.
// A reply from a previous connection must not populate the new Host's form.
func connectedCall[T any](ctx context.Context, s *Service, connection string, call func(*dsh.Client) (*T, error)) (T, error) {
	var zero T
	c := s.clientForConnection(connection)
	if c == nil {
		return zero, errDisconnected
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	result, err := call(c)
	if c != s.clientForConnection(connection) {
		return zero, errDisconnected
	}
	if err != nil {
		return zero, err
	}
	return *result, nil
}
