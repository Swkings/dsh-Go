package dsh

import (
	"context"
	"errors"
	"net/http"
	"slices"
)

var errHostTerminal = errors.New("terminal/unavailable")

// The bridge declares PTY support separately from its live owner check.
// A paired gateway can forward HTTP, but it is not a local owner connection.
func (c *Client) HostTerminalAvailable(ctx context.Context) bool {
	if c.paired || c.tunnel != nil || c.http == nil || c.cookie == nil {
		return false
	}
	bridge, err := c.Bridge(ctx, http.MethodGet, "/dsh-go/v1/capabilities", nil)
	if err != nil || obj(bridge)["v"] != float64(1) || !slices.Contains(list(obj(bridge)["capabilities"]), any("host-terminal")) {
		return false
	}
	status, err := c.Call(ctx, "hostTerminal/capabilities", nil)
	return err == nil && obj(status)["hostTerminal"] == true
}

// The attachment ID is created here, never supplied by a page. A retain
// subscription keeps an idle terminal alive but has no input channel.
func (c *Client) WatchHostTerminal(ctx context.Context, id string, inputs <-chan any, emit func(any)) error {
	if id == "" || !c.HostTerminalAvailable(ctx) {
		return errHostTerminal
	}
	if inputs == nil {
		return c.Subscribe(ctx, "hostTerminal/retain", object{"id": id}, emit)
	}
	return c.followTerminal(ctx, "hostTerminal", object{"id": id}, inputs, emit)
}
