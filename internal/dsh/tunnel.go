package dsh

import (
	"context"
	"maps"

	"github.com/Swkings/dsh-Go/internal/remote"
)

// WithTunnel waits for the host's own $events client ID before the desktop
// replaces its previous connection. The caller owns the underlying session.
func WithTunnel(ctx context.Context, session *remote.Session) (*Client, error) {
	life, cancel := context.WithCancel(context.Background())
	c := &Client{tunnel: session, life: life, cancel: cancel}
	if _, err := c.link(ctx); err != nil {
		cancel()
		return nil, err
	}
	return c, nil
}

// Remote streams have no uplink. The Host grants control to the latest
// attachment, and each successful unary call acknowledges one UI command.
func (c *Client) tunnelTerminal(ctx context.Context, args object, inputs <-chan any, emit func(any)) error {
	agentID, id := str(args["agentId"]), str(args["id"])
	if agentID == "" || id == "" {
		return errProtocol
	}
	return c.followTerminal(ctx, "terminal", object{"agentId": agentID, "id": id}, inputs, emit)
}

// Host terminals use the same ordered unary input even on direct connections.
func (c *Client) followTerminal(ctx context.Context, namespace string, target object, inputs <-chan any, emit func(any)) error {
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	target["attachmentId"] = uuid()
	frames := make(chan object)
	done := make(chan error, 1)
	go func() {
		done <- c.Subscribe(ctx, namespace+"/follow", target, func(item any) {
			select {
			case frames <- obj(item):
			case <-ctx.Done():
			}
		})
	}()
	writable := false
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-done:
			return err
		case frame := <-frames:
			switch frame["type"] {
			case "ack":
				continue
			case "snapshot", "state":
				info := obj(frame["info"])
				writable = info["controllerId"] == target["attachmentId"] && info["state"] == "running"
				if namespace == "hostTerminal" && frame["writable"] != true {
					writable = false
				}
				frame["writable"] = writable
			}
			emit(frame)
		case raw, ok := <-inputs:
			if !ok {
				inputs = nil
				continue
			}
			input := obj(raw)
			ack := object{"type": "ack", "sequence": input["sequence"]}
			if !writable {
				ack["refusal"] = "read-only"
				emit(ack)
				continue
			}
			cmd := maps.Clone(target)
			op := str(input["type"])
			switch op {
			case "write":
				cmd["data"] = input["data"]
			case "resize":
				cmd["cols"], cmd["rows"] = input["cols"], input["rows"]
			default:
				return errProtocol
			}
			if _, err := c.Call(ctx, namespace+"/"+op, cmd); err != nil {
				return err
			}
			emit(ack)
		}
	}
}
