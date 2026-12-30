package desktop

import (
	"context"
	"errors"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/remote"
	"github.com/Swkings/dsh-Go/internal/remote/transfer"
	"github.com/Swkings/dsh-Go/internal/remote/wire"
)

type CloudConnection struct {
	Name      string `json:"name"`
	DSH       bool   `json:"dsh"`
	Transport string `json:"transport"`
	Target    string `json:"target"`
}

func (s *Service) cloudLink() transfer.Link {
	s.mu.Lock()
	defer s.mu.Unlock()
	session := s.cloudSession
	if session == nil {
		return transfer.Link{}
	}
	return transfer.Link{RPC: session, Peer: transfer.Peer{
		Server: session.Server, HostID: session.HostID, DeviceID: session.DeviceID,
		HostName: session.HostName, Fingerprint: session.Fingerprint,
	}}
}

func (s *Service) WatchCloud(ctx context.Context, target string) error {
	link := s.cloudLink()
	if !link.Live() || link.ID() != target {
		return nil
	}
	select {
	case <-link.Done():
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) ConnectCloud(ctx context.Context, id, fingerprint string) (CloudConnection, error) {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	return s.connectCloud(ctx, id, fingerprint, nil)
}

// Only a fresh handshake with the same pinned peer can inherit a draft.
// No RPC from the failed connection is replayed.
func (s *Service) ReconnectCloud(ctx context.Context, target string) (CloudConnection, error) {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	link := s.cloudLink()
	if link.Live() || link.RPC == nil || link.ID() != target {
		return CloudConnection{}, errPairChanged
	}
	return s.connectCloud(ctx, link.HostID, "", s.cloudSession)
}

func (s *Service) connectCloud(ctx context.Context, id, fingerprint string, previous *remote.Session) (CloudConnection, error) {
	cfg, err := s.cloudConfig(ctx, id, fingerprint)
	if err != nil {
		return CloudConnection{}, err
	}
	if previous != nil && (previous.DeviceID != cfg.DeviceID || previous.Server != cfg.Server || previous.Fingerprint != cfg.Fingerprint) {
		return CloudConnection{}, errPairChanged
	}
	conn, err := wire.Dial(ctx, cfg)
	// Refresh only a rejected handshake. No Host operation has run yet.
	if failure, ok := errors.AsType[*wire.Error](err); ok && (failure.Code == "AUTH_INVALID" || failure.Code == "TOKEN_EXPIRED") {
		if err := s.cloud.Refresh(ctx, cfg.DeviceID, cfg.Token); err != nil {
			return CloudConnection{}, err
		}
		cfg, err = s.cloudConfig(ctx, id, "")
		if err != nil {
			return CloudConnection{}, err
		}
		conn, err = wire.Dial(ctx, cfg)
	}
	if err != nil {
		return CloudConnection{}, err
	}
	session, err := remote.Open(ctx, cfg, conn)
	if err != nil {
		return CloudConnection{}, err
	}
	ready, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	client, err := dsh.WithTunnel(ready, session)
	if err != nil {
		session.Close()
		return CloudConnection{}, err
	}
	peer := transfer.Peer{Server: session.Server, HostID: session.HostID, Fingerprint: session.Fingerprint, DeviceID: session.DeviceID}
	change := switchHost
	if previous != nil {
		change = resumeHost
	}
	s.replaceConnection(client, session, "cloud:"+peer.ID(), change)
	return CloudConnection{Name: cfg.HostName, DSH: session.HasDSH, Transport: session.Transport(), Target: s.cloudLink().ID()}, nil
}
