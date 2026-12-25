package desktop

import (
	"context"
	"errors"
	"strings"

	"github.com/Swkings/dsh-Go/internal/remote/account"
	"github.com/Swkings/dsh-Go/internal/remote/wire"
)

type CloudStatus struct {
	User         account.State `json:"user"`
	Connected    string        `json:"connected"`
	RetainedHost string        `json:"retainedHost"`
}

func (s *Service) CloudState() (CloudStatus, error) {
	state, err := s.cloud.Status()
	if err != nil {
		return CloudStatus{}, err
	}
	status := CloudStatus{User: state}
	s.mu.Lock()
	if session := s.cloudSession; session != nil {
		select {
		case <-session.Done():
			// The WebView still owns that host's drafts until disconnection.
			status.RetainedHost = session.HostID
		default:
			status.Connected = session.HostID
		}
	}
	s.mu.Unlock()
	return status, nil
}

func (s *Service) cloudSignInReady() error {
	status, err := s.CloudState()
	if err != nil {
		return err
	}
	if (status.Connected != "" || status.RetainedHost != "") && status.User.DeviceID == "" {
		return errors.New("ACCOUNT_AUTH_REQUIRED")
	}
	return nil
}

func (s *Service) CloudLogin(ctx context.Context, server, name, email, password string) error {
	if err := s.cloudSignInReady(); err != nil {
		return err
	}
	return s.cloud.Login(ctx, server, strings.TrimSpace(name), email, password)
}

func (s *Service) CloudProviders(ctx context.Context, server string) ([]account.Provider, error) {
	return s.cloud.Providers(ctx, server)
}

func (s *Service) CloudStartQR(ctx context.Context, server, name, provider string) (account.QR, error) {
	if err := s.cloudSignInReady(); err != nil {
		return account.QR{}, err
	}
	return s.cloud.StartQR(ctx, server, strings.TrimSpace(name), provider)
}

func (s *Service) CloudAwaitQR(ctx context.Context, id string) error {
	return s.cloud.AwaitQR(ctx, id)
}

func (s *Service) CloudHosts(ctx context.Context) ([]account.Host, error) {
	return s.cloud.Hosts(ctx)
}

func (s *Service) CloudRefresh(ctx context.Context, deviceID string) error {
	return s.cloud.Refresh(ctx, deviceID, "")
}

func (s *Service) cloudConfig(ctx context.Context, id, fingerprint string) (wire.Config, error) {
	return s.cloud.ConnectConfig(ctx, id, fingerprint)
}

type CloudLogoutResult struct {
	Revoked      bool `json:"revoked"`
	Disconnected bool `json:"disconnected"`
}

func (s *Service) CloudLogout(ctx context.Context, deviceID string) (CloudLogoutResult, error) {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	current, err := s.cloud.Status()
	if err != nil {
		return CloudLogoutResult{}, err
	}
	if current.DeviceID != deviceID {
		return CloudLogoutResult{}, errors.New("ACCOUNT_AUTH_REQUIRED")
	}
	// A refused refresh already removed the credentials. The user may
	// still have drafts on the old tunnel, so only close it after confirmation.
	if deviceID == "" {
		s.mu.Lock()
		session := s.cloudSession
		s.mu.Unlock()
		if session == nil {
			return CloudLogoutResult{}, nil
		}
		return CloudLogoutResult{Disconnected: s.dropCloud(session.DeviceID, "")}, nil
	}
	revoked, err := s.cloud.Logout(ctx)
	if err != nil {
		return CloudLogoutResult{}, err
	}
	return CloudLogoutResult{revoked, s.dropCloud(deviceID, "")}, nil
}

func (s *Service) CloudForgetHost(ctx context.Context, deviceID, id string) (bool, error) {
	return s.changeCloudHost(ctx, deviceID, id, false)
}

func (s *Service) CloudRemoveHost(ctx context.Context, deviceID, id string) (bool, error) {
	return s.changeCloudHost(ctx, deviceID, id, true)
}

func (s *Service) changeCloudHost(ctx context.Context, deviceID, id string, revoke bool) (bool, error) {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	if err := s.cloud.Forget(ctx, id, deviceID, revoke); err != nil {
		return false, err
	}
	return s.dropCloud(deviceID, id), nil
}

// Caller holds switchMu. Retiring one membership must never close a
// direct, SSH or unrelated Remote connection.
func (s *Service) dropCloud(deviceID, id string) bool {
	s.mu.Lock()
	session := s.cloudSession
	s.mu.Unlock()
	if session == nil || session.DeviceID != deviceID || id != "" && session.HostID != id {
		return false
	}
	s.replace(nil, nil, "")
	return true
}
