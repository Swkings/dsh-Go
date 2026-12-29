package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strconv"
	"strings"
)

var invalidHosts = errors.New("ssh/invalid-hosts-file")

// Match HostsController.prefsKey in app/lib/state/hosts_state.dart. Only
// non-runnable fields enter the preview. No key pin is trusted from a file.
func legacyHosts(data []byte) (sshProfiles, error) {
	rows, err := preferenceRows(data, "remote_ssh_hosts", invalidHosts)
	if err != nil {
		return nil, err
	}
	var result sshProfiles
	for _, raw := range rows {
		var saved struct {
			ID, Name, Host, User string
			Port                 int
		}
		if json.Unmarshal(raw, &saved) != nil || saved.ID == "" {
			continue
		}
		if saved.Port < 1 || saved.Port > 65535 {
			saved.Port = 22
		}
		name := strings.TrimSpace(saved.Name)
		if name == "" {
			name = saved.Host
		}
		p := SSHProfile{Name: name, Address: net.JoinHostPort(saved.Host, strconv.Itoa(saved.Port)), User: saved.User}
		if p.valid() && result.find(p.Address, p.User) < 0 {
			result = append(result, p)
		}
	}
	if len(result) == 0 && len(rows) > 0 {
		return nil, invalidHosts
	}
	return result, nil
}

func (s *Service) PreviewSSHProfiles(ctx context.Context) ([]SSHProfile, error) {
	data, err := s.pickPreferences(ctx, invalidHosts)
	if err != nil || data == nil {
		return nil, err
	}
	return legacyHosts(data)
}
