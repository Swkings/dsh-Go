package desktop

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Keep the original loopback authority for both the login cookie and mux.
// No plaintext forwarding socket is exposed on the client.
func (s *Service) ConnectSSH(ctx context.Context, line, address, user, password string) (string, error) {
	return s.connectSSH(ctx, line, address, user, password, mobilePlatform)
}

func (s *Service) connectSSH(ctx context.Context, line, address, user, password string, phone bool) (string, error) {
	u, token, err := launchURL(line)
	if err != nil {
		return "", err
	}
	if u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback() {
		return "", errors.New("ssh/expected-loopback")
	}
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	tunnel, err := s.openSSH(ctx, address, user, password, phone)
	if err != nil {
		return "", err
	}
	return s.attachSSH(ctx, tunnel, address, user, u.String(), token)
}

func (s *Service) attachSSH(ctx context.Context, tunnel *ssh.Client, address, user, base, token string) (string, error) {
	client, err := dsh.LoginWithDialer(ctx, base, token, tunnel.DialContext)
	if err != nil {
		tunnel.Close()
		return "", err
	}
	s.replace(client, tunnel, "ssh:"+user+"@"+address+" "+base)
	return user + "@" + address, nil
}

func (s *Service) openSSH(ctx context.Context, address, user, password string, phone bool) (*ssh.Client, error) {
	conf := &ssh.ClientConfig{User: user}
	if phone {
		s.pendingSSH = SSHProfile{}
		if password == "" {
			return nil, errors.New("ssh/password-required")
		}
		profiles, err := s.sshProfiles()
		if err != nil {
			return nil, err
		}
		var pin string
		if i := profiles.find(address, user); i >= 0 {
			pin = profiles[i].Fingerprint
		}
		// Stop the first handshake before authentication. Only a subsequent
		// connection after explicit confirmation may use the password.
		conf.HostKeyCallback = func(_ string, _ net.Addr, key ssh.PublicKey) error {
			fingerprint := ssh.FingerprintSHA256(key)
			if pin == "" {
				s.pendingSSH = SSHProfile{Address: address, User: user, Fingerprint: fingerprint}
				return verifySSH
			}
			if pin != fingerprint {
				return changedSSH
			}
			return nil
		}
	} else {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		conf.HostKeyCallback, err = knownhosts.New(filepath.Join(home, ".ssh", "known_hosts"))
		if err != nil {
			return nil, errors.New("ssh/known-hosts-unavailable")
		}
	}
	if password != "" {
		conf.Auth = []ssh.AuthMethod{ssh.Password(password)}
	} else {
		socket, err := net.Dial("unix", os.Getenv("SSH_AUTH_SOCK"))
		if err != nil {
			return nil, errors.New("ssh/agent-unavailable")
		}
		defer socket.Close()
		conf.Auth = []ssh.AuthMethod{ssh.PublicKeysCallback(agent.NewClient(socket).Signers)}
	}
	dialer := net.Dialer{Timeout: 15 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, errors.New("ssh/unreachable")
	}
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	wire, channels, requests, err := ssh.NewClientConn(conn, address, conf)
	stop()
	if err != nil {
		conn.Close()
		if errors.Is(err, verifySSH) {
			return nil, verifySSH
		}
		var mismatch *knownhosts.KeyError
		if errors.As(err, &mismatch) || errors.Is(err, changedSSH) {
			return nil, changedSSH
		}
		return nil, errors.New("ssh/handshake-failed")
	}
	conn.SetDeadline(time.Time{})
	return ssh.NewClient(wire, channels, requests), nil
}
