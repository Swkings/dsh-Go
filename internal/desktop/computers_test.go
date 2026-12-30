package desktop

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/vault"
)

type memoryStore struct {
	data   []byte
	locked bool
}

func (m *memoryStore) Read() ([]byte, error) { return m.data, nil }
func (m *memoryStore) Write(data []byte) error {
	if m.locked {
		return vault.ErrUnavailable
	}
	m.data = data
	return nil
}
func (m *memoryStore) Delete() error { m.data = nil; return nil }

func TestSavedComputerEngine(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	s, link := pairFixture(t, ctx)
	store := &memoryStore{locked: true}
	s.computers = store
	if _, err := s.ConnectPair(ctx, link, "Laptop", "", true); !errors.Is(err, vault.ErrUnavailable) {
		t.Fatal("unavailable storage must not consume the link", err)
	}
	store.locked = false
	if os.Getenv("DSH_TEST_ISOLATED_KEYRING") == "1" {
		s.computers = vault.Record(rand.Text())
		t.Cleanup(func() { s.computers.Delete() })
	}
	connection, err := s.ConnectPair(ctx, link, "Laptop", "", true)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(link)
	if bytes.Contains(store.data, []byte(u.Query().Get("s"))) {
		t.Fatal("the single-use pairing secret was retained")
	}
	s.Disconnect()
	next := New(func(string, any) {})
	next.computers = s.computers
	defer next.ServiceShutdown()
	hosts, err := next.SavedComputers()
	if err != nil || len(hosts) != 1 || hosts[0].Name != connection.Name {
		t.Fatal("missing saved host", err)
	}
	id := hosts[0].ID
	if _, err = next.ConnectSaved(ctx, id, false); err != nil {
		t.Fatal("could not authenticate after restart", err)
	}
	if _, err = next.Sessions(ctx); err != nil {
		t.Fatal("unable to use DSH on saved computer", err)
	}
	if err := next.ForgetComputer(id); err == nil || err.Error() != "gateway/in-use" {
		t.Fatal("active pairing was deleted")
	}
	next.Disconnect()
	state, err := s.Gateway(ctx, nil)
	if err != nil || len(state["devices"].([]any)) != 1 {
		t.Fatal("reconnect registered a second device", err)
	}
	device := state["devices"].([]any)[0].(map[string]any)
	if _, err := s.Gateway(ctx, map[string]any{"action": "remove", "id": device["id"]}); err != nil {
		t.Fatal(err)
	}
	if _, err := next.ConnectSaved(ctx, id, false); err == nil {
		t.Fatal("revoked device reconnected")
	}
	if err := next.ForgetComputer(id); err != nil {
		t.Fatal(err)
	}
	if list, err := next.SavedComputers(); err != nil || len(list) != 0 {
		t.Fatal("host was not forgotten", err)
	}
	if _, err := next.ConnectPair(ctx, "", "", "", false); err == nil || err.Error() != "gateway/not-paired" {
		t.Fatal("forgotten identity retained in memory", err)
	}
}

func TestConnectAgentsWithoutDSH(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	s, link := pairFixture(t, ctx)
	if state, err := s.Engine(ctx, "stop"); err != nil || state.Running {
		t.Fatal("could not stop isolated DSH", err)
	}
	connection, err := s.ConnectPair(ctx, link, "Laptop", "", false)
	if err != nil || connection.DSH {
		t.Fatal("agent-only connection failed", err)
	}
	if _, err := s.Sessions(ctx); !errors.Is(err, errDisconnected) {
		t.Fatal("session API accepted offline DSH")
	}
	p, err := s.Agent(ctx, "paired-info", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Agent(ctx, "paired", map[string]any{"id": p["id"], "op": "list", "args": map[string]any{"mode": "fast"}}); err != nil {
		t.Fatal("agent list failed", err)
	}
	if state, err := s.Engine(ctx, ""); err != nil || state.Running {
		t.Fatal("pairing must not start the engine", err)
	}
}

func TestSavedComputersStayIndependent(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	s, first := pairFixture(t, ctx)
	s.computers = new(memoryStore)
	original, err := s.ConnectPair(ctx, first, "Laptop", "", true)
	if err != nil {
		t.Fatal(err)
	}
	firstIdentity := s.identity
	_, second := pairFixture(t, ctx)
	current, err := s.ConnectPair(ctx, second, "Laptop", "", true)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.SavedComputers()
	if err != nil || len(list) != 2 || list[0].ID == list[1].ID {
		t.Fatal("distinct computers were not preserved", err)
	}
	s.tunnel.Close()
	if _, err := s.ReconnectPair(ctx, original.PairTarget); !errors.Is(err, errPairChanged) {
		t.Fatal("an old reconnect switched computers")
	}
	// A cached identity can change before login succeeds and the active
	// tunnel is replaced. Only the dropped tunnel determines the target.
	s.identity = firstIdentity
	if _, err := s.ReconnectPair(ctx, current.PairTarget); err != nil || s.identity.ComputerID() != list[1].ID {
		t.Fatal("reconnect followed the cached computer", err)
	}
	if _, err := s.ConnectSaved(ctx, list[0].ID, false); err != nil {
		t.Fatal("could not switch to the first computer", err)
	}
	if err := s.ForgetComputer(list[1].ID); err != nil {
		t.Fatal("could not forget the inactive computer", err)
	}
	if _, err := s.ConnectSaved(ctx, list[1].ID, false); err == nil {
		t.Fatal("forgotten computer was still available")
	}
	if _, err := s.Sessions(ctx); err != nil {
		t.Fatal("forgetting the other computer interrupted this one", err)
	}
	if remaining, err := s.SavedComputers(); err != nil || len(remaining) != 1 || remaining[0] != list[0] {
		t.Fatal("wrong saved computer survived", err)
	}
}
