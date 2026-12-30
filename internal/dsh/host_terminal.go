package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"time"
)

var errHostTerminal = errors.New("terminal/unavailable")

// An authenticated HTTP peer can read the engine's runtime snapshot even
// without owner privileges. Only an explicit v1 refusal rules out a PTY.
func (c *Client) SessionPTYUnsupported(ctx context.Context) bool {
	if c.tunnel != nil {
		return false
	}
	ctx, release := c.scoped(ctx)
	defer release()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	res, err := c.request(ctx, http.MethodGet, "/dsh-go/v1/runtime-capabilities", nil)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if res.StatusCode != http.StatusOK || kind != "application/json" {
		return false
	}
	const limit = 128 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	var snapshot map[string]json.RawMessage
	var shell object
	return err == nil && len(data) <= limit && json.Unmarshal(data, &snapshot) == nil &&
		string(snapshot["v"]) == "1" && json.Unmarshal(snapshot["shell"], &shell) == nil && shell["pty"] == "unsupported"
}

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
