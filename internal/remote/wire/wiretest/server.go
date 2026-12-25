// Package wiretest connects the Go client to a repository HostTunnel using
// a loopback signaling gateway. The gateway never sees decrypted RPC frames.
package wiretest

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote/wire"
	"github.com/coder/websocket"
	"github.com/flynn/noise"
)

type object = map[string]any

type Server struct {
	URL, HostID, HostIdentityKey string
	Config                       wire.Config
	Mux                          *http.ServeMux

	mu          sync.Mutex
	host        *websocket.Conn
	client, key string
	online      chan struct{}
	peers       map[string]*pair
	attach      bool
	dropOffers  bool
}

type pair struct {
	client  *websocket.Conn
	tickets map[string]string
	data    map[string]*websocket.Conn
}

func (s *Server) SetClient(deviceID, identityKey string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.client, s.key = deviceID, identityKey
}

func (s *Server) DropOffers() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropOffers = true
}

func Start(t *testing.T, baseURL, token string, attach bool) *Server {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is required for Remote HostTunnel integration")
	}
	if exec.Command(node, "-e", "process.exit(typeof WebSocket === 'function' ? 0 : 1)").Run() != nil {
		t.Skip("Node with WebSocket support required")
	}
	key := func() noise.DHKey {
		p, err := noise.DH25519.GenerateKeypair(rand.Reader)
		if err != nil {
			t.Fatal("temporary identity unavailable")
		}
		return p
	}
	host, client := key(), key()
	s := &Server{HostID: rand.Text(), HostIdentityKey: base64.RawURLEncoding.EncodeToString(host.Public), Mux: http.NewServeMux(), online: make(chan struct{}, 1), peers: map[string]*pair{}, attach: attach}
	s.Mux.HandleFunc("/ws/v1/connect", s.socket)
	s.Mux.HandleFunc("/ws/v1/relay", s.socket)
	s.Mux.HandleFunc("/fixture/descriptor", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		json.NewEncoder(w).Encode(object{"role": "client", "identityKey": s.key, "deviceId": s.client})
	})
	server := httptest.NewServer(s.Mux)
	t.Cleanup(server.Close)
	s.URL = server.URL
	s.Config = wire.Config{Server: s.URL, Gateway: s.URL, DeviceID: rand.Text(), HostID: s.HostID, Token: rand.Text(), HostKey: host.Public, DeviceKey: client, HostName: "test"}
	s.SetClient(s.Config.DeviceID, base64.RawURLEncoding.EncodeToString(client.Public))
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(root, "internal", "remote", "wire", "wiretest", "host.mjs")); err == nil {
			break
		}
		if filepath.Dir(root) == root {
			t.Fatal("HostTunnel fixture not found")
		}
		root = filepath.Dir(root)
	}
	b, err := json.Marshal(object{"key": host.Private, "deviceId": s.HostID, "url": s.URL, "access": rand.Text(), "base": baseURL, "token": token})
	if err != nil {
		t.Fatal("fixture setup failed")
	}
	home := t.TempDir()
	cmd := exec.CommandContext(t.Context(), node, filepath.Join(root, "internal", "remote", "wire", "wiretest", "host.mjs"))
	cmd.Env = []string{"HOME=" + home, "USERPROFILE=" + home, "DSH_HOME=" + home, "DSH_GO_STUN_URLS=", "DSH_GO_DISABLE_NATIVE_RTC=1", "DSH_GO_NO_HOST_ENV_PROBE=1"}
	cmd.Dir = home
	cmd.Stdin = bytes.NewReader(b)
	if err = cmd.Start(); err != nil {
		t.Fatal("HostTunnel unavailable")
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	select {
	case <-s.online:
	case <-time.After(8 * time.Second):
		t.Fatal("HostTunnel did not connect")
	}
	return s
}

func write(ws *websocket.Conn, kind string, p object) error {
	b, _ := json.Marshal(object{"v": 1, "id": rand.Text(), "type": kind, "timestamp": time.Now().UnixMilli(), "payload": p})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return ws.Write(ctx, websocket.MessageText, b)
}

func (s *Server) socket(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(1 << 20)
	defer ws.CloseNow()
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		for id, p := range s.peers {
			if p.client == ws {
				delete(s.peers, id)
				_ = write(s.host, "error", object{"code": "CONNECTION_FAILED", "connectionId": id, "message": "closed"})
			}
		}
	}()
	for {
		_, b, err := ws.Read(r.Context())
		if err != nil {
			return
		}
		var m struct {
			Type    string
			Payload object
		}
		if json.Unmarshal(b, &m) != nil {
			return
		}
		s.mu.Lock()
		ok := s.forward(ws, m.Type, m.Payload)
		s.mu.Unlock()
		if !ok {
			return
		}
	}
}

func (s *Server) forward(ws *websocket.Conn, kind string, p object) bool {
	id, _ := p["connectionId"].(string)
	switch kind {
	case "hello":
		host := p["role"] == "host"
		if host {
			s.host = ws
		} else if p["deviceId"] != s.client {
			return false
		}
		if write(ws, "hello.ack", object{
			"protocol": 1, "serverVersion": "1.0", "connectionSessionId": rand.Text(), "heartbeatIntervalMs": 25000,
			"maxControlFrameBytes": 64 << 10, "maxRelayFrameBytes": 1 << 20, "capabilities": p["capabilities"], "webrtcEnabled": true,
		}) != nil {
			return false
		}
		if host {
			select {
			case s.online <- struct{}{}:
			default:
			}
		}
		return write(ws, "ping", object{"nonce": rand.Text()}) == nil
	case "pong":
		return true
	case "connect.request":
		if p["hostDeviceId"] != s.HostID {
			return false
		}
		id = rand.Text()
		pair := &pair{client: ws, tickets: map[string]string{}, data: map[string]*websocket.Conn{}}
		s.peers[id] = pair
		incoming := object{"connectionId": id, "clientDeviceId": s.client, "clientIdentityKey": s.key, "authorization": "account", "preferredTransports": p["preferredTransports"]}
		s.assign(pair, s.HostID, incoming)
		return write(s.host, "connect.incoming", incoming) == nil
	}
	pair := s.peers[id]
	if pair == nil {
		return ws == s.host
	}
	peer := s.host
	if ws == s.host {
		peer = pair.client
	}
	switch kind {
	case "connect.accepted":
		if s.dropOffers {
			p["webrtcFallbackTimeoutMs"] = 200
		}
		s.assign(pair, s.client, p)
	case "signal.offer", "signal.ice":
		if s.dropOffers {
			return true
		}
	case "relay.attach":
		device, _ := p["deviceId"].(string)
		if pair.tickets[device] == "" || p["ticket"] != pair.tickets[device] {
			return false
		}
		delete(pair.tickets, device)
		pair.data[device] = ws
		return write(ws, "relay.ready", object{"connectionId": id, "deviceId": device, "peerDeviceId": p["peerDeviceId"], "epoch": 7}) == nil
	case "relay":
		if s.attach {
			device, _ := p["targetDeviceId"].(string)
			peer = pair.data[device]
			if peer == nil || ws == s.host || ws == pair.client {
				return false
			}
		}
	}
	return write(peer, kind, p) == nil || ws == s.host
}

func (s *Server) assign(pair *pair, device string, p object) {
	if !s.attach {
		return
	}
	pair.tickets[device] = rand.Text()
	p["relayTicket"] = pair.tickets[device]
	p["relayEndpoint"] = "ws" + strings.TrimPrefix(s.URL, "http") + "/ws/v1/relay"
	p["relayNodeId"] = "test"
	p["relayEpoch"] = 7
}
