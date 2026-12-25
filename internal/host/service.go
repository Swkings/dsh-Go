package host

import (
	"context"
	"errors"
	"os"
	"time"
)

var errHostChanged = errors.New("host-changed")

// ManageLocal never boots an offline host. In particular, a pending confirmation
// belongs to the process the user saw, not a replacement on the same port.
func ManageLocal(ctx context.Context, op string, args map[string]any) (map[string]any, error) {
	p, err := localPaths()
	if err != nil {
		return nil, err
	}
	c, err := discover(ctx, p.file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, errHostChanged
	}
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if c.startedAt == 0 {
		return nil, errors.New("host-invalid-response")
	}
	if op != "host-service" && args["startedAt"] != c.startedAt {
		return nil, errHostChanged
	}

	var cmd map[string]any
	switch op {
	case "host-service":
	case "host-stop":
		cmd = map[string]any{"action": "stop"}
	case "host-autostart":
		on, ok := args["on"].(bool)
		if !ok {
			return nil, errors.New("bad-request")
		}
		cmd = map[string]any{"autostart": on}
	default:
		return nil, errors.New("bad-request")
	}
	data, err := c.request(ctx, "agent-host", cmd)
	if err != nil {
		return nil, err
	}
	if op == "host-stop" {
		if err := c.waitForRelease(ctx); err != nil {
			return nil, err
		}
		return map[string]any{"stopped": true}, nil
	}
	// The host reads the OS login item again after each change.
	autostart := pick(data["autostart"], "supported", "on", "needsLogin")
	on, hasState := autostart["on"].(bool)
	if _, ok := autostart["supported"].(bool); !ok || !hasState || data["startedAt"] != c.startedAt {
		return nil, errors.New("host-invalid-response")
	}
	if op == "host-autostart" && on != args["on"] {
		return nil, errors.New("host-autostart-unchanged")
	}
	return map[string]any{"startedAt": c.startedAt, "autostart": autostart}, nil
}

// The stop response is sent before the host closes the gateway, agents and
// managed DSH. Only then does it release host.json.
func (c *Client) waitForRelease(ctx context.Context) error {
	timeout := time.NewTimer(30 * time.Second)
	defer timeout.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		entry, err := readInstance(c.file)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !c.matches(entry) {
			return errHostChanged
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timeout.C:
			return errors.New("host-stop-timeout")
		case <-tick.C:
		}
	}
}
