package wire

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Swkings/dsh-Go/internal/version"
	"github.com/coder/websocket"
)

const (
	controlLimit = 64 << 10
	relayLimit   = 1 << 20
)

type packet struct {
	frame
	source *websocket.Conn
	data   []byte
	err    error
}

type link struct {
	client               *Conn
	control, relay       *websocket.Conn
	id, device, host     string
	in                   chan packet
	controlMax, relayMax atomic.Int64
	heartbeat            atomic.Int64
	direct               directChannel
}

type directChannel interface {
	send(context.Context, []byte) error
	close()
}

// Dial authenticates one device and pins the peer to the account's approved key.
// The context bounds setup. Call Close to release an established connection.
func Dial(ctx context.Context, cfg Config) (*Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if cfg.Token == "" || cfg.HostID == "" || cfg.DeviceID == "" ||
		strings.ContainsRune(cfg.HostID+cfg.DeviceID, 0) ||
		len(cfg.DeviceKey.Private) != 32 || len(cfg.DeviceKey.Public) != 32 || len(cfg.HostKey) != 32 {
		return nil, invalid()
	}
	c := &Conn{events: make(chan Event, 64), write: make(chan struct{}, 1)}
	c.ctx, c.cancel = context.WithCancelCause(context.Background())
	l := &link{client: c, device: cfg.DeviceID, host: cfg.HostID, in: make(chan packet, 16)}
	l.controlMax.Store(controlLimit)
	l.relayMax.Store(relayLimit)
	c.disconnect = l.close
	if err := l.connect(ctx, cfg); err != nil {
		c.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return c, nil
}

func (l *link) close() {
	if l.control != nil {
		l.control.CloseNow()
	}
	if l.relay != nil && l.relay != l.control {
		l.relay.CloseNow()
	}
	if l.direct != nil {
		l.direct.close()
	}
}

func (l *link) socket(ctx context.Context, endpoint string, secure bool) (*websocket.Conn, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.Scheme != "wss" && (secure || u.Scheme != "ws") {
		return nil, invalid()
	}
	ws, _, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{HTTPClient: &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}})
	if err != nil {
		return nil, failed()
	}
	ws.SetReadLimit(relayLimit)
	go l.read(ws)
	return ws, nil
}

func (l *link) push(p packet) {
	select {
	case l.in <- p:
	case <-l.client.Done():
	}
}

func (l *link) read(ws *websocket.Conn) {
	for {
		kind, b, err := ws.Read(l.client.ctx)
		if err != nil {
			l.push(packet{err: socketError(err)})
			return
		}
		f, err := decode(b)
		if err != nil || kind != websocket.MessageText {
			l.push(packet{err: invalid()})
			return
		}
		l.push(packet{frame: f, source: ws, data: b})
	}
}

func (l *link) limit(ws *websocket.Conn, kind string) int64 {
	if ws != l.control || kind == "relay" {
		return l.relayMax.Load()
	}
	return l.controlMax.Load()
}

func (l *link) send(ctx context.Context, ws *websocket.Conn, kind string, p object) error {
	b, err := newFrame(kind, p).encode()
	if err != nil {
		return err
	}
	if int64(len(b)) > l.limit(ws, kind) {
		return &Error{Code: "FRAME_TOO_LARGE"}
	}
	ctx, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	if err := ws.Write(ctx, websocket.MessageText, b); err != nil {
		return failed()
	}
	return nil
}

func (l *link) signal(ctx context.Context, kind string, p object) error {
	p["connectionId"] = l.id
	p["targetDeviceId"] = l.host
	return l.send(ctx, l.control, kind, p)
}

func (l *link) check(ctx context.Context, m packet) (bool, error) {
	if m.err != nil {
		return false, m.err
	}
	if m.source == nil {
		return true, nil
	}
	if int64(len(m.data)) > l.limit(m.source, m.Type) {
		return false, invalid()
	}
	p := m.Payload
	if m.source == l.control {
		l.heartbeat.Store(time.Now().UnixMilli())
	}
	switch m.Type {
	case "ping":
		if str(p["nonce"]) == "" {
			return false, invalid()
		}
		return false, l.send(ctx, m.source, "pong", object{"nonce": p["nonce"]})
	case "pong", "transport.selected":
		return false, nil
	case "error", "connect.rejected":
		if p["connectionId"] != nil && l.id != "" && p["connectionId"] != l.id {
			return false, nil
		}
		if m.Type == "connect.rejected" && p["code"] == nil {
			return false, &Error{Code: "CONNECTION_REJECTED"}
		}
		return false, peerError(p)
	case "relay.detach":
		return false, failed()
	case "signal.ice", "signal.answer", "relay", "secure.handshake":
		if p["connectionId"] != l.id || p["targetDeviceId"] != l.device {
			return false, invalid()
		}
	}
	return true, nil
}

func (l *link) wait(ctx context.Context, source *websocket.Conn, kind string) (object, error) {
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case m := <-l.in:
			ok, err := l.check(ctx, m)
			if err != nil {
				return nil, err
			}
			if !ok || m.Type == "signal.answer" || m.Type == "signal.ice" {
				continue
			}
			if m.source != source || m.Type != kind {
				return nil, invalid()
			}
			return m.Payload, nil
		}
	}
}

func positive(n any, max int) int {
	x, _ := n.(float64)
	if x < 1 || x > float64(max) || float64(int(x)) != x {
		return 0
	}
	return int(x)
}

func (l *link) hello(ctx context.Context, cfg Config) (object, []string, error) {
	offered := []string{"transport.relay", "transport.relay.attach", "gateway.discovery.v1"}
	if cfg.ICE != nil {
		offered = append(offered, "transport.lan", "transport.p2p", "transport.turn")
	}
	err := l.send(ctx, l.control, "hello", object{
		"role": "client", "deviceId": l.device, "accessToken": cfg.Token,
		"protocols": []int{1}, "capabilities": offered, "clientVersion": version.Version,
	})
	if err != nil {
		return nil, nil, err
	}
	ack, err := l.wait(ctx, l.control, "hello.ack")
	if err != nil {
		return nil, nil, err
	}
	ctrl, relay := positive(ack["maxControlFrameBytes"], controlLimit), positive(ack["maxRelayFrameBytes"], relayLimit)
	ms := positive(ack["heartbeatIntervalMs"], 1<<31-1)
	if ack["protocol"] != float64(1) {
		return nil, nil, &Error{Code: "UNSUPPORTED_VERSION"}
	}
	if str(ack["serverVersion"]) == "" || str(ack["connectionSessionId"]) == "" || ctrl == 0 || relay == 0 || ms == 0 {
		return nil, nil, invalid()
	}
	if enabled, ok := ack["webrtcEnabled"]; ok && enabled != true && enabled != false {
		return nil, nil, invalid()
	}
	l.controlMax.Store(int64(ctrl))
	l.relayMax.Store(int64(relay))
	go l.watch(time.Duration(ms) * time.Millisecond)
	caps, ok := ack["capabilities"].([]any)
	if _, present := ack["capabilities"]; !present {
		caps = []any{"transport.relay"}
	} else if !ok {
		return nil, nil, invalid()
	}
	for _, v := range caps {
		if !slices.Contains(offered, str(v)) {
			return nil, nil, &Error{Code: "CAPABILITY_NOT_SUPPORTED"}
		}
	}
	if len(caps) > 128 {
		return nil, nil, invalid()
	}
	var preferred []string
	for _, kind := range []string{"lan", "p2p", "turn", "relay"} {
		if (kind == "relay" || ack["webrtcEnabled"] != false) && slices.Contains(caps, any("transport."+kind)) {
			preferred = append(preferred, kind)
		}
	}
	if len(preferred) == 0 {
		return nil, nil, &Error{Code: "CAPABILITY_NOT_SUPPORTED"}
	}
	return ack, preferred, nil
}

func (l *link) watch(interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-l.client.Done():
			return
		case now := <-t.C:
			if now.Sub(time.UnixMilli(l.heartbeat.Load())) >= 3*interval {
				l.push(packet{err: &Error{Code: "HEARTBEAT_TIMEOUT", Retryable: true}})
				return
			}
		}
	}
}

func (l *link) connect(ctx context.Context, cfg Config) error {
	gateway := strings.TrimRight(cfg.Gateway, "/")
	if !strings.HasPrefix(gateway, "https://") && !strings.HasPrefix(gateway, "http://") {
		return invalid()
	}
	secure := strings.HasPrefix(gateway, "https://")
	ws, err := l.socket(ctx, "ws"+strings.TrimPrefix(gateway, "http")+"/ws/v1/connect", secure)
	if err != nil {
		return err
	}
	l.control = ws
	ack, preferred, err := l.hello(ctx, cfg)
	if err != nil {
		return err
	}
	if err = l.send(ctx, ws, "connect.request", object{"hostDeviceId": l.host, "preferredTransports": preferred}); err != nil {
		return err
	}
	p, err := l.wait(ctx, ws, "connect.accepted")
	if err != nil {
		return err
	}
	l.id = str(p["connectionId"])
	if l.id == "" || strings.ContainsRune(l.id, 0) {
		return invalid()
	}
	if epoch, ok := p["relayEpoch"]; ok {
		n, ok := epoch.(float64)
		if !ok || n < 0 || n > 1<<53-1 || n != float64(int64(n)) {
			return invalid()
		}
	}
	if preferred[0] != "relay" {
		if err = l.openRTC(ctx, cfg, preferred, ack, p); err != nil {
			return err
		}
	}
	if l.direct == nil {
		if !slices.Contains(preferred, "relay") {
			return failed()
		}
		if err = l.attach(ctx, p, secure); err != nil {
			return err
		}
		l.client.transport = "relay"
	}
	if err = l.signal(ctx, "transport.selected", object{"transport": l.client.transport}); err != nil {
		return err
	}
	return l.handshake(ctx, cfg)
}

func (l *link) attach(ctx context.Context, p object, secure bool) error {
	if p["relayEndpoint"] == nil && p["relayTicket"] == nil {
		l.relay = l.control
		return nil
	}
	if str(p["relayTicket"]) == "" {
		return invalid()
	}
	ws, err := l.socket(ctx, str(p["relayEndpoint"]), secure)
	if err != nil {
		return err
	}
	l.relay = ws
	if err = l.send(ctx, ws, "relay.attach", object{
		"connectionId": l.id, "deviceId": l.device, "peerDeviceId": l.host, "ticket": p["relayTicket"],
	}); err != nil {
		return err
	}
	ready, err := l.wait(ctx, ws, "relay.ready")
	if err != nil {
		return err
	}
	if ready["connectionId"] != l.id || p["relayEpoch"] != nil && ready["epoch"] != p["relayEpoch"] ||
		ready["deviceId"] != nil && ready["deviceId"] != l.device ||
		ready["peerDeviceId"] != nil && ready["peerDeviceId"] != l.host {
		return invalid()
	}
	return nil
}
