package desktop

import (
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/Swkings/dsh-Go/internal/vault"
)

// SSHProfile contains connection metadata only. The DSH URL and SSH password
// are single-use inputs and never enter the profile store.
type SSHProfile struct {
	Name        string `json:"name"`
	Address     string `json:"address"`
	User        string `json:"user"`
	Fingerprint string `json:"fingerprint"`
}

var (
	invalidSSH = errors.New("ssh/invalid-profile")
	verifySSH  = errors.New("ssh/verify-host")
	changedSSH = errors.New("ssh/unknown-or-changed-host")
)

func (p SSHProfile) valid() bool {
	host, rawPort, err := net.SplitHostPort(p.Address)
	port, portErr := strconv.ParseUint(rawPort, 10, 16)
	return err == nil && portErr == nil && port != 0 && host != "" && p.User != "" &&
		!strings.ContainsAny(host, "@/\\?# \t\r\n\x00") && !strings.ContainsAny(p.User, "\r\n\x00")
}

type sshProfiles []SSHProfile

func (p sshProfiles) find(address, user string) int {
	return slices.IndexFunc(p, func(item SSHProfile) bool {
		return item.Address == address && item.User == user
	})
}

// The same switch lock protects connection verification and an explicit change
// of trust. An ordinary profile rename cannot replace a key.
func (s *Service) sshProfiles() (sshProfiles, error) {
	data, err := s.sshStore.Read()
	if err != nil || data == nil {
		return nil, err
	}
	var profiles sshProfiles
	if json.Unmarshal(data, &profiles) != nil || profiles == nil {
		return nil, vault.ErrInvalid
	}
	return profiles, nil
}

func (s *Service) SSHProfiles() ([]SSHProfile, error) {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	return s.sshProfiles()
}

func (s *Service) PendingSSHKey(address, user string) string {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	if s.pendingSSH.Address == address && s.pendingSSH.User == user {
		return s.pendingSSH.Fingerprint
	}
	return ""
}

func (s *Service) SaveSSHProfile(name, address, user, accepted string) error {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	item := SSHProfile{Name: strings.TrimSpace(name), Address: address, User: user}
	if !item.valid() {
		return invalidSSH
	}
	if item.Name == "" {
		item.Name = address
	}
	profiles, err := s.sshProfiles()
	if err != nil {
		return err
	}
	index := profiles.find(address, user)
	if index >= 0 {
		item.Fingerprint = profiles[index].Fingerprint
	}
	if accepted != "" {
		seen := s.pendingSSH
		if item.Fingerprint != "" || seen.Address != address || seen.User != user || seen.Fingerprint != accepted {
			return changedSSH
		}
		item.Fingerprint = accepted
	}
	if index >= 0 {
		profiles[index] = item
	} else {
		profiles = append(profiles, item)
	}
	data, err := json.Marshal(profiles)
	if err != nil {
		return err
	}
	if err = s.sshStore.Write(data); err != nil {
		return err
	}
	s.pendingSSH = SSHProfile{}
	return nil
}

func (s *Service) ForgetSSHProfile(address, user string) error {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	profiles, err := s.sshProfiles()
	if err != nil {
		return err
	}
	s.pendingSSH = SSHProfile{}
	idx := profiles.find(address, user)
	if idx < 0 {
		return nil
	}
	if len(profiles) == 1 {
		return s.sshStore.Delete()
	}
	data, err := json.Marshal(slices.Delete(profiles, idx, idx+1))
	if err != nil {
		return err
	}
	return s.sshStore.Write(data)
}
