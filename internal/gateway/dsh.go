package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/host"
)

func (s *Session) AgentHost() *host.Client {
	return host.NewRemote(s.token, &http.Transport{DialContext: s.Dial("agents"), IdleConnTimeout: 30 * time.Second})
}

var ErrDSHOffline = errors.New("gateway/dsh-not-running")

// Discover only a running DSH. Pairing does not authorize installing or
// starting software on the remote computer.
func (s *Session) Login(ctx context.Context) (*dsh.Client, error) {
	client := s.AgentHost()
	defer client.Close()
	status, err := client.DSH(ctx, "")
	if err != nil {
		return nil, err
	}
	if !status.Running {
		return nil, ErrDSHOffline
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", status.Port)
	return dsh.LoginPaired(ctx, base, status.Token, s.Dial("dsh"))
}
