package desktop

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/gateway"
	"github.com/Swkings/dsh-Go/internal/host"
)

func (s *Service) SavedComputers() ([]gateway.Computer, error) {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	return gateway.Saved(s.computers)
}

func (s *Service) ReadComputerSettings(key string) (gateway.ComputerSettings, error) {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	return gateway.ReadComputerSettings(s.computers, key)
}

func (s *Service) SaveComputerSettings(key, revision, name, relay, token string, clearToken bool) error {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	return s.identity.SaveComputerSettings(s.computers, key, revision, name, relay, token, clearToken)
}

func (s *Service) ForgetComputer(key string) error {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	if session, ok := s.tunnel.(*gateway.Session); ok && session.ComputerID == key {
		return errors.New("gateway/in-use")
	}
	if err := gateway.Forget(s.computers, key); err != nil {
		return err
	}
	if s.identity.ComputerID() == key {
		s.identity = gateway.Identity{}
	}
	return nil
}

type PairConnection struct {
	PairTarget string `json:"pairTarget,omitempty"`
	Name       string `json:"name"`
	DSH        bool   `json:"dsh"`
}

func (s *Service) ConnectSaved(ctx context.Context, key string, find bool) (PairConnection, error) {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	return s.connectSaved(ctx, key, find)
}

func (s *Service) connectSaved(ctx context.Context, key string, find bool) (PairConnection, error) {
	session, err := s.identity.Reconnect(ctx, s.computers, key, find)
	if err != nil {
		return PairConnection{}, err
	}
	return s.loginPair(ctx, session, true, switchHost)
}

// An empty link reconnects the most recently authenticated computer.
func (s *Service) ConnectPair(ctx context.Context, link, name, relayToken string, remember bool) (PairConnection, error) {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	var session *gateway.Session
	var err error
	switch {
	case remember:
		session, err = s.identity.Remember(ctx, s.computers, link, name, relayToken)
	case link != "":
		var guest gateway.Identity
		session, err = guest.Connect(ctx, link, name, relayToken)
		if err == nil {
			s.identity = guest
		}
	default:
		session, err = s.identity.Connect(ctx, "", name, relayToken)
	}
	if err != nil {
		return PairConnection{}, err
	}
	return s.loginPair(ctx, session, remember, switchHost)
}

func (s *Service) loginPair(ctx context.Context, session *gateway.Session, remembered bool, change connectionChange) (PairConnection, error) {
	c, err := session.Login(ctx)
	// A live Agent-only gateway cannot retry the dropped chat. Keep its
	// original target until DSH is reachable again.
	if err != nil && (!errors.Is(err, gateway.ErrDSHOffline) || change == resumeHost && s.client != nil) {
		session.Close()
		return PairConnection{}, err
	}
	owner := ""
	if remembered {
		owner = "pair:" + session.ComputerID
	}
	s.replaceConnection(c, session, owner, change)
	result := PairConnection{Name: session.Name, DSH: c != nil}
	if remembered {
		result.PairTarget = s.paired.id
	}
	return result, nil
}

type pairedHost struct {
	id, name string
	client   *host.Client
	cloud    *dsh.Client
	mu       sync.Mutex
	channel  *host.Channel
	closed   bool
}

func newPairedHost(session *gateway.Session) *pairedHost {
	return &pairedHost{id: rand.Text(), name: session.Name, client: session.AgentHost()}
}

func cloudHost(name string, client *dsh.Client) *pairedHost {
	return &pairedHost{id: rand.Text(), name: name, cloud: client}
}

func (p *pairedHost) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	if p.channel != nil {
		p.channel.Close()
	}
	if p.client != nil {
		p.client.Close()
	}
}

var errPairChanged = errors.New("gateway/pair-changed")

func (p *pairedHost) connect(ctx context.Context, emit func(map[string]any)) (*host.Channel, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, errPairChanged
	}
	if p.channel != nil && p.channel.Alive() {
		return p.channel, nil
	}
	if p.cloud != nil {
		p.channel = host.TunnelAgents(p.cloud, emit)
		return p.channel, nil
	}
	ch, err := p.client.Agents(ctx, emit)
	if err == nil {
		p.channel = ch
	}
	return ch, err
}

// A dialog or pending approval may outlive a host switch. Route by the
// pairing session that opened it, never by whichever computer is active now.
func (s *Service) pairedAgent(ctx context.Context, route string, args map[string]any) (map[string]any, error) {
	s.mu.Lock()
	p := s.paired
	s.mu.Unlock()
	if p == nil {
		return nil, errors.New("gateway/pair-required")
	}
	if route == "paired-info" {
		return map[string]any{"id": p.id, "name": p.name}, nil
	}
	if args["id"] != p.id {
		return nil, errPairChanged
	}
	op, _ := args["op"].(string)
	switch op {
	case "list", "sessions", "open", "attach", "detach", "close", "submit", "submission", "cancel",
		"permission", "question", "rename", "model", "effort", "compact",
		"handoff", "inventory", "instruction-file", "instruction-file-save",
		"hive-watch", "hive-room", "hive-stop", "ask-answer", "room-open", "room-say",
		"room-add", "room-answer", "room-assign", "room-stop", "room-delete", "room-seat-add":
	default:
		return nil, errors.New("gateway/unsupported-operation")
	}
	current := func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.paired == p
	}
	ch, err := p.connect(ctx, func(data map[string]any) {
		if current() {
			s.emit("agent", map[string]any{"paired": p.id, "data": data})
		}
	})
	if err != nil {
		return nil, err
	}
	params, _ := args["args"].(map[string]any)
	result, err := ch.Call(ctx, op, params)
	if err == nil && !current() {
		return nil, errPairChanged
	}
	return result, err
}
