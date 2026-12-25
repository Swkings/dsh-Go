package host

import (
	"context"
	"errors"
	"net"
)

var ErrSSHHost = errors.New("ssh/agent-start-failed")

// StartForwardedDSH uses the same loopback checks and authenticated lifecycle
// API as the local host. Only DSH's own login stays with the connection.
func StartForwardedDSH(ctx context.Context, data []byte, dial func(context.Context, string, string) (net.Conn, error)) (DSHStatus, error) {
	entry, err := parseInstance(data)
	if err != nil {
		return DSHStatus{}, ErrSSHHost
	}
	client, err := connectInstance(ctx, "", entry, dial)
	if err != nil {
		return DSHStatus{}, ErrSSHHost
	}
	defer client.Close()
	state, err := client.DSH(ctx, "start")
	if err != nil || !state.Running {
		if err != nil && err.Error() == "not-installed" {
			return DSHStatus{}, errors.New("ssh/dsh-not-installed")
		}
		return DSHStatus{}, errors.New("ssh/dsh-start-failed")
	}
	return state, nil
}
