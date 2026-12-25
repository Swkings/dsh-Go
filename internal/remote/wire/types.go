// Package wire connects to DSH Remote's authenticated control and data channels.
package wire

import (
	"context"

	"github.com/flynn/noise"
)

// Config stays in Go. Gateway is the HTTP(S) origin returned for this host.
type Config struct {
	Server      string
	Fingerprint string
	Gateway     string
	Token       string
	DeviceID    string
	HostID      string
	HostName    string
	DeviceKey   noise.DHKey
	HostKey     []byte
	// ICE is called for a connection ID on this gateway. A nil callback
	// restricts the negotiation to the relay transport.
	ICE func(context.Context, string) ([]ICEServer, error)
}

type ICEServer struct {
	URLs       []string
	Username   string
	Credential string
}

type Event struct {
	Name string
	Data map[string]any
}

// Error exposes only the protocol code. A peer's message can contain secrets.
type Error struct {
	Details   map[string]any
	Remote    bool
	Code      string
	Retryable bool
}

func (e *Error) Error() string { return e.Code }
