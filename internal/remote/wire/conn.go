package wire

import (
	"context"
	"sync"
	"sync/atomic"
)

type object = map[string]any
type result struct {
	value any
	err   error
}
type pending struct {
	method   string
	response chan result
}

// Conn owns one authenticated connection. A new Dial always creates fresh
// transport and Noise state, including after a lost relay or WebRTC channel.
type Conn struct {
	ctx        context.Context
	cancel     context.CancelCauseFunc
	closeOnce  sync.Once
	disconnect func()
	transport  string
	large      atomic.Bool
	events     chan Event
	pending    sync.Map
	write      chan struct{}
	send       func(context.Context, []byte) error
}

func (c *Conn) Transport() string     { return c.transport }
func (c *Conn) EnableLargeMessages()  { c.large.Store(true) }
func (c *Conn) Events() <-chan Event  { return c.events }
func (c *Conn) Done() <-chan struct{} { return c.ctx.Done() }
func (c *Conn) Close() error {
	c.shutdown(failed())
	return nil
}

func (c *Conn) shutdown(err error) {
	c.closeOnce.Do(func() {
		c.cancel(err)
		c.disconnect()
	})
}

func (c *Conn) limit() int {
	if c.large.Load() {
		return 16 << 20
	}
	return 4 << 20
}

func failed() error  { return &Error{Code: "CONNECTION_FAILED", Retryable: true} }
func invalid() error { return &Error{Code: "INVALID_MESSAGE"} }

func (c *Conn) Call(ctx context.Context, method string, params map[string]any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := context.Cause(c.ctx); err != nil {
		return nil, err
	}
	req := newFrame("rpc.request", object{"method": method, "params": params})
	b, err := req.encode()
	if err != nil {
		return nil, err
	}
	if len(b) > c.limit() {
		return nil, &Error{Code: "FRAME_TOO_LARGE"}
	}
	p := pending{method: method, response: make(chan result, 1)}
	c.pending.Store(req.ID, p)
	defer c.pending.Delete(req.ID)
	// A cancelled waiter must never advance the Noise write counter.
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.Done():
		return nil, context.Cause(c.ctx)
	case c.write <- struct{}{}:
	}
	if ctx.Err() != nil || c.ctx.Err() != nil {
		<-c.write
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, context.Cause(c.ctx)
	}
	err = c.send(ctx, b)
	if err != nil {
		c.shutdown(failed())
	}
	<-c.write
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, context.Cause(c.ctx)
	}
	select {
	case r := <-p.response:
		return r.value, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.Done():
		select {
		case r := <-p.response:
			return r.value, r.err
		default:
			return nil, context.Cause(c.ctx)
		}
	}
}

func (c *Conn) deliver(f frame) error {
	p := f.Payload
	switch f.Type {
	case "event":
		name, _ := p["event"].(string)
		data, _ := p["data"].(object)
		if name == "" {
			return invalid()
		}
		// The stream consumer can be waiting for a transfer.read on this
		// very connection. Never block the RPC reader behind that event.
		select {
		case c.events <- Event{Name: name, Data: data}:
		default:
			return &Error{Code: "SLOW_CONSUMER", Retryable: true}
		}
	case "rpc.response", "rpc.error":
		id, _ := p["requestId"].(string)
		if id == "" {
			return invalid()
		}
		v, ok := c.pending.LoadAndDelete(id)
		if !ok {
			return nil
		}
		call := v.(pending)
		res := result{value: p["result"]}
		if f.Type == "rpc.error" {
			res = result{err: rpcError(p)}
		} else if call.method == "remote.secure.negotiate" {
			// Another message can follow the response before Call returns.
			if m, _ := res.value.(object); m["maxMessageBytes"] == float64(16<<20) {
				c.EnableLargeMessages()
			} else {
				res = result{err: invalid()}
			}
		}
		call.response <- res
	default:
		return invalid()
	}
	return nil
}
