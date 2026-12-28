package desktop

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func TestProviderConnection(t *testing.T) {
	var requests atomic.Int32
	s, _ := commandHost(t, func(context.Context, string, commandObject) commandObject {
		requests.Add(1)
		return nil
	})
	connection, err := s.PromptConnection()
	if err != nil {
		t.Fatal(err)
	}
	expired := connection + "-expired"
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if !errors.Is(err, errDisconnected) || requests.Load() != 0 {
			t.Fatal("submitted a stale form to the current host")
		}
	}
	_, err = s.Providers(ctx, expired)
	check(err)
	_, err = s.DiscoverProvider(ctx, expired, "", "", "")
	check(err)
	_, err = s.CreateProvider(ctx, expired, 0, dsh.ProviderDraft{})
	check(err)
	_, err = s.SetProviderKey(ctx, expired, 0, "", "")
	check(err)
	_, err = s.RemoveProviderKey(ctx, expired, 0, "")
	check(err)
	_, err = s.RemoveProvider(ctx, expired, 0, "")
	check(err)

	result, err := connectedCall(ctx, s, connection, func(*dsh.Client) (*dsh.ProviderSettings, error) {
		s.Disconnect()
		return &dsh.ProviderSettings{Revision: 7}, nil
	})
	check(err)
	if result.Revision != 0 {
		t.Fatal("late reply reached the replacement form")
	}
}
