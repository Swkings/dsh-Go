//go:build server && ohos

package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
	"golang.org/x/crypto/ssh"
)

// Test the actual ABI selected for ArkWeb. Even on Linux, password auth
// must not run before native trust has survived a document change.
func TestArkSSH(t *testing.T) {
	if os.Getenv("DSH_ARK_TEST_MODULE") == "" {
		t.Skip("requires the built native addon")
	}
	base, token := testengine.Start(t)
	engine, _ := url.Parse(base)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	key := func() ssh.Signer {
		_, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		signer, err := ssh.NewSignerFromKey(private)
		if err != nil {
			t.Fatal(err)
		}
		return signer
	}
	initial, changed := key(), key()
	var logins atomic.Int32
	go func() {
		for attempt := 1; ; attempt++ {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			config := &ssh.ServerConfig{PasswordCallback: func(user ssh.ConnMetadata, value []byte) (*ssh.Permissions, error) {
				logins.Add(1)
				if user.User() != "test" || string(value) != "once" {
					return nil, errors.New("denied")
				}
				return nil, nil
			}}
			if attempt < 3 {
				config.AddHostKey(initial)
			} else {
				config.AddHostKey(changed)
			}
			go forwardEngine(conn, config, engine.Host)
		}
	}()
	request, _ := json.Marshal(map[string]string{
		"ssh":         listener.Addr().String(),
		"fingerprint": ssh.FingerprintSHA256(initial.PublicKey()),
		"launch":      base + "/?token=" + url.QueryEscape(token),
	})
	testAddon(t, string(request))
	if logins.Load() != 1 {
		t.Fatal("SSH authentication occurred without a confirmed, matching key")
	}
}

func forwardEngine(conn net.Conn, config *ssh.ServerConfig, engine string) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(25 * time.Second))
	server, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	defer server.Close()
	go ssh.DiscardRequests(requests)
	for request := range channels {
		var target struct {
			Host       string
			Port       uint32
			Origin     string
			OriginPort uint32
		}
		if request.ChannelType() != "direct-tcpip" || ssh.Unmarshal(request.ExtraData(), &target) != nil ||
			net.JoinHostPort(target.Host, strconv.Itoa(int(target.Port))) != engine {
			request.Reject(ssh.Prohibited, "only the isolated engine is available")
			continue
		}
		upstream, err := net.Dial("tcp", engine)
		if err != nil {
			request.Reject(ssh.ConnectionFailed, "engine unavailable")
			continue
		}
		stream, events, err := request.Accept()
		if err != nil {
			upstream.Close()
			continue
		}
		go ssh.DiscardRequests(events)
		go func() { defer upstream.Close(); io.Copy(upstream, stream) }()
		go func() { defer stream.Close(); io.Copy(stream, upstream) }()
	}
}
