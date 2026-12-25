package desktop

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type sshFixture struct {
	config  *ssh.ServerConfig
	allow   func(string) bool
	session func(ssh.NewChannel)
	count   atomic.Int32
}

func (f *sshFixture) listen(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go f.serveForward(conn)
		}
	}()
	return listener.Addr().String()
}

func (f *sshFixture) serveForward(conn net.Conn) {
	defer conn.Close()
	client, channels, requests, err := ssh.NewServerConn(conn, f.config)
	if err != nil {
		return
	}
	defer client.Close()
	go ssh.DiscardRequests(requests)
	for channel := range channels {
		if f.session != nil && channel.ChannelType() == "session" {
			go f.session(channel)
			continue
		}
		var request struct {
			Host       string
			Port       uint32
			Origin     string
			OriginPort uint32
		}
		if channel.ChannelType() != "direct-tcpip" || ssh.Unmarshal(channel.ExtraData(), &request) != nil ||
			!f.allow(net.JoinHostPort(request.Host, strconv.Itoa(int(request.Port)))) {
			channel.Reject(ssh.Prohibited, "unexpected destination")
			continue
		}
		upstream, err := net.Dial("tcp", net.JoinHostPort(request.Host, strconv.Itoa(int(request.Port))))
		if err != nil {
			channel.Reject(ssh.ConnectionFailed, "DSH unavailable")
			continue
		}
		stream, reqs, err := channel.Accept()
		if err != nil {
			upstream.Close()
			continue
		}
		f.count.Add(1)
		go ssh.DiscardRequests(reqs)
		go func() { defer upstream.Close(); io.Copy(upstream, stream) }()
		go func() { defer stream.Close(); io.Copy(stream, upstream) }()
	}
}

func TestEngineSSH(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	u, _ := url.Parse(base)
	key := sshTestKey(t)
	var authenticated atomic.Int32
	config := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		authenticated.Add(1)
		if c.User() == "test" && string(p) == "test" {
			return nil, nil
		}
		return nil, errors.New("denied")
	}}
	config.AddHostKey(key)
	fixture := sshFixture{config: config, allow: func(target string) bool { return u.Host == target }}
	addr := fixture.listen(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".ssh")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	trust := func(host ssh.Signer) {
		line := knownhosts.Line([]string{addr}, host.PublicKey()) + "\n"
		if err := os.WriteFile(filepath.Join(dir, "known_hosts"), []byte(line), 0600); err != nil {
			t.Fatal(err)
		}
	}
	events := make(chan any, 1)
	s := New(func(_ string, v any) {
		select {
		case events <- v:
		case <-ctx.Done():
		}
	})
	defer s.ServiceShutdown()
	line := base + "/?token=" + url.QueryEscape(token)
	s.sshStore = new(memoryStore)
	phoneLogin := func() error {
		_, err := s.connectSSH(ctx, line, addr, "test", "test", true)
		return err
	}
	if err := phoneLogin(); !errors.Is(err, verifySSH) || authenticated.Load() != 0 {
		t.Fatalf("first connection reached authentication or skipped verification: %v", err)
	}
	pin := s.PendingSSHKey(addr, "test")
	if pin == "" || pin != ssh.FingerprintSHA256(key.PublicKey()) || s.PendingSSHKey(addr, "other") != "" {
		t.Fatal("host key was not scoped to its login")
	}
	if err := s.SaveSSHProfile("phone", addr, "test", pin); err != nil {
		t.Fatal(err)
	}
	if err := phoneLogin(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Sessions(ctx); err != nil || authenticated.Load() != 1 {
		t.Fatal("confirmed login did not reach the isolated engine")
	}
	// A changed key must not allow authentication or another first-use prompt.
	s.sshStore = new(memoryStore)
	wrong := ssh.FingerprintSHA256(sshTestKey(t).PublicKey())
	s.pendingSSH = SSHProfile{Address: addr, User: "test", Fingerprint: wrong}
	if err := s.SaveSSHProfile("changed", addr, "test", wrong); err != nil {
		t.Fatal(err)
	}
	if err := phoneLogin(); !errors.Is(err, changedSSH) || authenticated.Load() != 1 || s.PendingSSHKey(addr, "test") != "" {
		t.Fatal("changed mobile key was not blocked before authentication")
	}
	trust(sshTestKey(t))
	if _, err := s.ConnectSSH(ctx, line, addr, "test", "test"); err == nil || err.Error() != "ssh/unknown-or-changed-host" {
		t.Fatal("changed host was not rejected")
	}
	trust(key)
	if _, err := s.ConnectSSH(ctx, line, addr, "test", "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Sessions(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Subscribe("work", "workspace/follow", nil); err != nil {
		t.Fatal(err)
	}
	select {
	case v := <-events:
		frame, _ := v.(map[string]any)["value"].(map[string]any)
		if frame["type"] != "baseline" || fixture.count.Load() < 2 {
			t.Fatal("missing forwarded HTTP or WebSocket")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func sshTestKey(t *testing.T) ssh.Signer {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return key
}
