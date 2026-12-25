// Package remote maps DSH web operations onto a single authenticated Remote
// connection. Session-scoped handles never migrate between connections.
package remote

import (
	"context"
	"errors"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote/wire"
)

type object = map[string]any

type Connection interface {
	Call(context.Context, string, map[string]any) (any, error)
	Events() <-chan wire.Event
	Done() <-chan struct{}
	Close() error
	Transport() string
}

type Session struct {
	Server, HostID, DeviceID, Fingerprint, HostName string
	HasDSH                                          bool
	connection                                      Connection
	capabilities                                    map[string]bool
	version                                         string
}

var (
	errProtocol = errors.New("remote/invalid-response")
	errClosed   = errors.New("remote/connection-closed")
)

func obj(v any) object { m, _ := v.(object); return m }
func str(v any) string { s, _ := v.(string); return s }

func (s *Session) Has(name string) bool  { return s.capabilities[name] }
func (s *Session) Done() <-chan struct{} { return s.connection.Done() }
func (s *Session) Close() error          { return s.connection.Close() }
func (s *Session) Transport() string     { return s.connection.Transport() }

func (s *Session) Call(ctx context.Context, method string, params map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case <-s.Done():
		return nil, errClosed
	default:
		if _, ok := ctx.Deadline(); !ok {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, 65*time.Second)
			defer cancel()
		}
		return s.connection.Call(ctx, method, params)
	}
}

func Open(ctx context.Context, cfg wire.Config, connection Connection) (*Session, error) {
	s := &Session{Server: cfg.Server, HostID: cfg.HostID, DeviceID: cfg.DeviceID, HostName: cfg.HostName,
		Fingerprint: cfg.Fingerprint, connection: connection, capabilities: make(map[string]bool)}
	if err := s.negotiate(ctx); err != nil {
		connection.Close()
		return nil, err
	}
	return s, nil
}

func (s *Session) negotiate(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	reply, err := s.Call(ctx, "harness.transport.describe", object{})
	if err != nil {
		return err
	}
	desc := obj(reply)
	caps, ok := desc["capabilities"].([]any)
	if !ok || len(caps) > 128 {
		return errProtocol
	}
	for _, raw := range caps {
		name := str(raw)
		if name == "" || s.Has(name) {
			return errProtocol
		}
		s.capabilities[name] = true
	}
	v3 := s.Has("harness.remote.v3")
	if v3 && s.Has("harness.remote.v1") {
		return errProtocol
	}
	if !v3 && !s.Has("agent.backends.v1") && !s.Has("dsh.go.agents.v1") {
		return errors.New("HARNESS_VERSION_INCOMPATIBLE")
	}
	s.HasDSH = v3 && desc["hasDsh"] != false && !s.Has("dshgo.agents-only.v1")
	s.version = str(desc["harnessVersion"])
	if s.Has("remote.secure.16m.v1") {
		const limit = 16 << 20
		reply, err := s.Call(ctx, "remote.secure.negotiate", object{"maxMessageBytes": limit})
		if err != nil {
			if refusal, ok := errors.AsType[*wire.Error](err); !ok || !refusal.Remote || (refusal.Code != "METHOD_NOT_FOUND" && refusal.Code != "FEATURE_NOT_SUPPORTED") {
				return err
			}
		} else {
			if obj(reply)["maxMessageBytes"] != float64(limit) {
				return errProtocol
			}
		}
	}
	if s.Has("remote.history.compact.v1") {
		// The Go transcript consumes full history, including assistant tool rows.
		reply, err := s.Call(ctx, "remote.history.configure", object{"compact": false})
		if err != nil {
			return err
		}
		if len(obj(reply)) != 1 || obj(reply)["compact"] != false {
			return errProtocol
		}
	}
	return nil
}
