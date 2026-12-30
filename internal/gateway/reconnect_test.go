package gateway

import (
	"errors"
	"net"
	"testing"
	"time"
)

func TestSessionDoneAfterEOF(t *testing.T) {
	local, peer := net.Pipe()
	s := &Session{socket: local, streams: make(map[uint32]*stream), done: make(chan struct{})}
	go s.receive()
	peer.Close()
	select {
	case <-s.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("gateway EOF did not release watchers")
	}
	s.Close()
	if _, err := s.Dial("dsh")(t.Context(), "tcp", ""); !errors.Is(err, net.ErrClosed) {
		t.Fatal("closed gateway still accepted a stream")
	}
}

func TestReconnectSessionRequiresBothPinnedKeys(t *testing.T) {
	pinned, _ := savedRelay(t)
	other, _ := savedRelay(t)
	book := computers{DeviceKey: pinned.key, Hosts: []computerRecord{{Peer: pinned.peer}}}
	store := new(settingsStore)
	if err := book.save(store); err != nil {
		t.Fatal(err)
	}
	// Even a matching short index cannot substitute for the full keys.
	for _, previous := range []*Session{
		{ComputerID: pinned.ComputerID(), peer: other.peer, device: pinned.key.Public},
		{ComputerID: pinned.ComputerID(), peer: pinned.peer, device: other.key.Public},
	} {
		if _, err := other.ReconnectSession(t.Context(), store, previous); err == nil || err.Error() != "gateway/computer-changed" {
			t.Fatal("identity change was not rejected before dialing")
		}
	}
}
