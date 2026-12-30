// Package gateway connects to the desktop Agent Host using its existing
// dshgo://pair and dsh-go-gateway/1 protocols.
package gateway

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Swkings/dsh-Go/internal/version"
	"github.com/flynn/noise"
)

type Identity struct {
	key        noise.DHKey
	peer       []byte
	addresses  []string
	relay      string
	relayToken string
}

// A new link selects a new relay. Never forward a previous relay credential to it.
func (id *Identity) Connect(ctx context.Context, link, name, relayToken string) (*Session, error) {
	var pair string
	next := *id
	if link != "" {
		u, err := url.Parse(strings.TrimSpace(link))
		if err != nil || u.Scheme != "dshgo" || u.Host != "pair" {
			return nil, errors.New("gateway/invalid-link")
		}
		query := u.Query()
		next.peer, err = base64.RawURLEncoding.Strict().DecodeString(query.Get("k"))
		pair = query.Get("s")
		if err != nil || len(next.peer) != 32 || query.Get("v") != "1" || pair == "" {
			return nil, errors.New("gateway/invalid-link")
		}
		next.addresses = nil
		for _, addr := range strings.Split(query.Get("a"), ",") {
			host, _, err := net.SplitHostPort(addr)
			if err == nil && net.ParseIP(host) != nil {
				next.addresses = append(next.addresses, addr)
			}
		}
		next.relay, next.relayToken = "", ""
		if raw := query.Get("r"); raw != "" {
			next.relay, err = relayURL(raw, next.peer)
			if err != nil {
				return nil, err
			}
		}
		if len(next.addresses) == 0 && next.relay == "" {
			return nil, errors.New("gateway/no-lan-address")
		}
		if next.key.Private == nil {
			next.key, err = noise.DH25519.GenerateKeypair(rand.Reader)
			if err != nil {
				return nil, err
			}
		}
	} else if next.peer == nil {
		return nil, errors.New("gateway/not-paired")
	}

	if next.relay != "" && relayToken != "" {
		next.relayToken = relayToken
	}
	socket, err := next.dial(ctx, next.relayToken)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { socket.Close() })
	session, err := next.handshake(socket, name, pair)
	stop()
	if err != nil || ctx.Err() != nil {
		socket.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	*id = next
	go session.receive()
	return session, nil
}

type Session struct {
	Name       string
	ComputerID string
	peer       []byte
	device     []byte
	done       chan struct{}
	token      string
	socket     net.Conn
	tx, rx     *noise.CipherState
	writer     sync.Mutex
	mu         sync.Mutex
	streams    map[uint32]*stream
	next       uint32
}

func (id *Identity) handshake(socket net.Conn, name, pair string) (*Session, error) {
	socket.SetDeadline(time.Now().Add(10 * time.Second))
	handshake, err := noise.NewHandshakeState(noise.Config{
		CipherSuite: noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256),
		Pattern:     noise.HandshakeIK, Initiator: true, Prologue: []byte("dsh-go-gateway/1"),
		StaticKeypair: id.key, PeerStatic: id.peer,
	})
	if err != nil {
		return nil, err
	}
	hello := map[string]any{"v": 1, "name": name, "platform": version.Platform}
	if pair != "" {
		hello["pair"] = pair
	}
	body, _ := json.Marshal(hello)
	msg, _, _, err := handshake.WriteMessage(nil, body)
	failed := errors.New("gateway/handshake-failed")
	if err != nil || writeFrame(socket, msg) != nil {
		return nil, failed
	}
	reply, err := readFrame(socket)
	if err != nil {
		return nil, failed
	}
	payload, tx, rx, err := handshake.ReadMessage(nil, reply)
	var host struct {
		V                  int
		Name, Token, Error string
	}
	if err != nil || json.Unmarshal(payload, &host) != nil || host.V != 1 {
		return nil, failed
	}
	switch host.Error {
	case "expired", "unknown", "version":
		return nil, errors.New("gateway/" + host.Error)
	case "":
		if host.Token == "" {
			return nil, failed
		}
	default:
		return nil, failed
	}
	s := &Session{
		Name: host.Name, ComputerID: id.ComputerID(), peer: id.peer, device: id.key.Public,
		token: host.Token, socket: socket, tx: tx, rx: rx,
		streams: make(map[uint32]*stream), next: 1, done: make(chan struct{}),
	}
	// The gateway activates a device only after its first encrypted frame.
	if err := s.send(ping, 0, nil); err != nil {
		return nil, err
	}
	socket.SetDeadline(time.Time{})
	return s, nil
}

func readFrame(r io.Reader) ([]byte, error) {
	var size [2]byte
	if _, err := io.ReadFull(r, size[:]); err != nil {
		return nil, err
	}
	data := make([]byte, binary.BigEndian.Uint16(size[:]))
	_, err := io.ReadFull(r, data)
	return data, err
}

func writeFrame(w io.Writer, data []byte) error {
	buf := binary.BigEndian.AppendUint16(nil, uint16(len(data)))
	_, err := w.Write(append(buf, data...))
	return err
}

func (s *Session) send(kind byte, id uint32, content []byte) error {
	frame := binary.BigEndian.AppendUint32([]byte{kind}, id)
	s.writer.Lock()
	defer s.writer.Unlock()
	data, err := s.tx.Encrypt(nil, nil, append(frame, content...))
	if err == nil {
		s.socket.SetWriteDeadline(time.Now().Add(20 * time.Second))
		err = writeFrame(s.socket, data)
	}
	if err != nil {
		s.Close()
		return net.ErrClosed
	}
	return nil
}

func (s *Session) receive() {
	defer s.Close()
	for {
		s.socket.SetReadDeadline(time.Now().Add(40 * time.Second))
		data, err := readFrame(s.socket)
		if err != nil {
			return
		}
		frame, err := s.rx.Decrypt(nil, nil, data)
		if err != nil || len(frame) < 5 {
			return
		}
		id := binary.BigEndian.Uint32(frame[1:5])
		switch frame[0] {
		case ping:
			s.send(pong, 0, nil)
		case pong:
		case open:
			s.send(reset, id, nil)
		default:
			s.mu.Lock()
			st := s.streams[id]
			s.mu.Unlock()
			if st != nil {
				st.handle(frame[0], frame[5:])
			}
		}
	}
}

func (s *Session) Done() <-chan struct{} { return s.done }

func (s *Session) Close() error {
	s.socket.Close()
	s.mu.Lock()
	streams := s.streams
	if streams != nil {
		s.streams = nil
		close(s.done)
	}
	s.mu.Unlock()
	for _, st := range streams {
		st.shutdown(net.ErrClosed)
	}
	return nil
}
