package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote"
	"github.com/coder/websocket"
)

var errDisconnected = errors.New("dsh/mux-disconnected")

// Each generation has exactly one $events stream. Opening separate sockets
// for tools would let a tool receive a chat approval instead of the chat.
type mux struct {
	tunnel    *remote.Session
	socket    *websocket.Conn
	clientID  string
	home      string
	eventsID  string
	listScope string
	ready     chan struct{}
	done      chan struct{}
	err       error

	mu             sync.Mutex
	streams        map[string]*subscription
	pending        map[string]pendingRequest
	attentionWake  chan struct{}
	alertFeeds     map[*alertFeed]struct{}
	cordisWake     chan struct{}
	pluginsWake    chan struct{}
	fullAttachment *bool // protected by Client.mu and scoped to this connection
	noRawUpload    bool  // a 404 from this ready generation only, under Client.mu
}

type subscription struct {
	session  string
	goal     bool
	sessions bool
	skills   bool
	ctx      context.Context
	queue    chan delivery
}

type delivery struct {
	item any
	host *Event
	end  bool
	err  error
}

func (c *Client) link(ctx context.Context) (*mux, error) {
	c.mu.Lock()
	if c.mux == nil {
		c.mux = &mux{
			ready: make(chan struct{}), done: make(chan struct{}),
			streams: make(map[string]*subscription), pending: make(map[string]pendingRequest),
		}
		go c.runMux(c.mux)
	}
	m := c.mux
	c.mu.Unlock()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-m.done:
		return nil, m.err
	case <-m.ready:
		return m, nil
	}
}

func (c *Client) runMux(m *mux) {
	m.err = m.serve(c)
	m.retireRequests()
	c.mu.Lock()
	c.mux = nil
	close(m.done)
	c.mu.Unlock()
}

func (m *mux) serve(c *Client) error {
	ctx, cancel := context.WithTimeout(c.life, 15*time.Second)
	defer cancel()
	if c.tunnel != nil {
		m.tunnel = c.tunnel
	} else {
		header := make(http.Header)
		header.Set("Cookie", c.cookie.Name+"="+c.cookie.Value)
		ws, res, err := websocket.Dial(ctx, c.base+"/api/remote.mux", &websocket.DialOptions{HTTPClient: c.http, HTTPHeader: header})
		if err != nil {
			if res != nil {
				return &HTTPError{res.StatusCode}
			}
			return errDisconnected
		}
		m.socket = ws
		defer ws.CloseNow()
		// The default 32 KiB cannot carry a normal follow snapshot.
		ws.SetReadLimit(64 << 20)
	}
	m.eventsID = uuid()
	if err := m.open(ctx, m.eventsID, "$events", nil); err != nil {
		return err
	}
	frame, err := m.read(ctx)
	if err != nil {
		return err
	}
	value := obj(frame["value"])
	if frame["streamId"] != m.eventsID || frame["type"] != "item" || value["type"] != "ready" || str(value["clientId"]) == "" {
		return errProtocol
	}
	m.clientID = str(value["clientId"])
	m.home = str(obj(value["host"])["home"])
	m.listScope = uuid()
	close(m.ready)
	cancel()
	for {
		frame, err = m.read(c.life)
		if err != nil {
			return err
		}
		id := str(frame["streamId"])
		if id == m.eventsID {
			if frame["type"] != "item" {
				return errDisconnected
			}
			m.hostEvent(c.life, obj(frame["value"]))
			continue
		}
		m.mu.Lock()
		sub := m.streams[id]
		m.mu.Unlock()
		if sub == nil {
			continue
		} // A late item after local cancellation.
		item := delivery{item: frame["value"]}
		switch frame["type"] {
		case "error":
			item.err = remoteError(frame["error"])
		case "end":
			item.end = true
		case "item":
		default:
			return errProtocol
		}
		sub.deliver(c.life, item)
	}
}

func (s *subscription) deliver(ctx context.Context, item delivery) {
	if s.skills {
		// An invalidation only asks for another read. Collapse bursts while
		// the previous request is in flight, without delaying other streams.
		select {
		case s.queue <- delivery{}:
		default:
		}
		return
	}
	select {
	case s.queue <- item:
	case <-s.ctx.Done():
	case <-ctx.Done():
	}
}

func (m *mux) read(ctx context.Context) (object, error) {
	if m.tunnel != nil {
		frame, err := m.tunnel.ReadFrame(ctx)
		if err == nil && frame["streamId"] == m.eventsID {
			frame["value"], err = m.tunnel.Resolve(ctx, frame["value"])
		}
		return frame, err
	}
	kind, b, err := m.socket.Read(ctx)
	if err != nil {
		return nil, errDisconnected
	}
	var frame object
	if kind != websocket.MessageText || json.Unmarshal(b, &frame) != nil || str(frame["streamId"]) == "" {
		return nil, errProtocol
	}
	return frame, nil
}

func (m *mux) write(ctx context.Context, frame object) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if m.tunnel != nil {
		return m.tunnel.WriteFrame(ctx, frame)
	}
	b, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	if err := m.socket.Write(ctx, websocket.MessageText, b); err != nil {
		return errDisconnected
	}
	return nil
}

func (m *mux) open(ctx context.Context, id, method string, args object) error {
	if args == nil {
		args = object{}
	}
	return m.write(ctx, object{"type": "open", "streamId": id, "endpoint": method, "payload": object{"args": args}})
}

func (c *Client) Subscribe(ctx context.Context, method string, args map[string]any, emit func(any)) error {
	return c.Duplex(ctx, method, args, nil, emit)
}

// Duplex streams input as items. Closing inputs half-closes the uplink.
// Cancellation stops observation, never the underlying job.
func (c *Client) Duplex(ctx context.Context, method string, args map[string]any, inputs <-chan any, emit func(any)) error {
	if c.tunnel != nil && method == "terminal/attach" {
		return c.tunnelTerminal(ctx, args, inputs, emit)
	}
	return c.stream(ctx, method, args, inputs, "", func(d delivery) error { emit(d.item); return nil })
}

func (c *Client) stream(ctx context.Context, method string, args object, inputs <-chan any, session string, handle func(delivery) error) error {
	if !validEndpoint(method) {
		return errors.New("dsh/invalid-endpoint")
	}
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	m, err := c.link(ctx)
	if err != nil {
		return err
	}
	id := uuid()
	sub := &subscription{session: session, goal: method == "session/control", ctx: ctx, queue: make(chan delivery, 32)}
	var pending []Event
	m.mu.Lock()
	m.streams[id] = sub
	for _, e := range m.pending {
		if sub.accepts(e.Event) {
			pending = append(pending, e.Event)
		}
	}
	m.mu.Unlock()
	finished := false
	defer func() {
		cancel()
		m.mu.Lock()
		delete(m.streams, id)
		m.mu.Unlock()
		if !finished {
			_ = m.write(c.life, object{"type": "cancel", "streamId": id})
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	// coder/websocket aborts the whole connection if a write context is
	// cancelled. Only the client owns the shared connection.
	if err := m.open(c.life, id, method, args); err != nil {
		return err
	}
	for _, e := range pending {
		if err := handle(delivery{host: &e}); err != nil {
			return err
		}
	}
	for {
		var d delivery
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-m.done:
			select {
			case d = <-sub.queue:
			default:
				return m.err
			}
		case d = <-sub.queue:
		case v, ok := <-inputs:
			frame := object{"type": "item", "streamId": id, "value": v}
			if !ok {
				inputs = nil
				frame = object{"type": "end", "streamId": id}
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := m.write(c.life, frame); err != nil {
				return err
			}
			continue
		}
		if d.end || d.err != nil {
			finished = true
			return d.err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if c.tunnel != nil {
			d.item, err = c.tunnel.Resolve(ctx, d.item)
			if err != nil {
				return err
			}
		}
		if err := handle(d); err != nil {
			return err
		}
	}
}
