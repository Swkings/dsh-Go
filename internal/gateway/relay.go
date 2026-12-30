package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func relayURL(raw string, peer []byte) (string, error) {
	invalid := errors.New("gateway/invalid-relay")
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") || strings.HasSuffix(u.Host, ":") {
		return "", invalid
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return "", invalid
		}
	}
	switch u.Scheme {
	case "https", "wss":
		u.Scheme = "wss"
	case "http", "ws":
		name := strings.ToLower(u.Hostname())
		addr, _ := netip.ParseAddr(name)
		if !addr.IsPrivate() && !addr.IsLoopback() && !addr.IsLinkLocalUnicast() &&
			!netip.MustParsePrefix("100.64.0.0/10").Contains(addr) &&
			name != "localhost" && !strings.HasSuffix(name, ".local") && !strings.HasSuffix(name, ".localhost") && !strings.HasSuffix(name, ".test") {
			return "", invalid
		}
		u.Scheme = "ws"
	default:
		return "", invalid
	}
	sum := sha256.Sum256(peer)
	u.RawQuery = "id=" + base64.RawURLEncoding.EncodeToString(sum[:])
	return u.JoinPath("v1/dial").String(), nil
}

func (id *Identity) dial(ctx context.Context, auth string) (net.Conn, error) {
	dialer := net.Dialer{Timeout: 3 * time.Second}
	for _, address := range id.addresses {
		socket, err := dialer.DialContext(ctx, "tcp", address)
		if err == nil {
			return socket, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if id.relay == "" {
		return nil, errors.New("gateway/unreachable")
	}
	return dialRelay(ctx, id.relay, auth)
}

func dialRelay(ctx context.Context, endpoint, auth string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// Authentication belongs only to the user-selected relay, never to a redirect.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ws, _, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{HTTPClient: client})
	if err != nil {
		return nil, errors.New("gateway/relay-unreachable")
	}
	u, _ := url.Parse(endpoint)
	dial := map[string]any{"type": "dial", "v": 1, "target": u.Query().Get("id")}
	if auth != "" {
		dial["auth"] = auth
	}
	if err := wsjson.Write(ctx, ws, dial); err == nil {
		kind, data, err := ws.Read(ctx)
		var reply struct{ Type, StreamID, Code string }
		if err == nil && kind == websocket.MessageText && json.Unmarshal(data, &reply) == nil {
			if reply.Type == "ready" && reply.StreamID != "" {
				// The dial's context ends here. The session now owns the socket.
				return websocket.NetConn(context.Background(), ws, websocket.MessageBinary), nil
			}
			// Untrusted relay errors cannot impersonate Host admission decisions.
			if reply.Type == "error" && (reply.Code == "unauthorized" || reply.Code == "relay-auth") {
				ws.CloseNow()
				return nil, errors.New("gateway/relay-auth")
			}
		}
	}
	ws.CloseNow()
	return nil, errors.New("gateway/relay-unavailable")
}
