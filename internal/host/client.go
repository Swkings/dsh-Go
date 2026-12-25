package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"sync/atomic"
	"time"
)

var errOffline = errors.New("host-offline")

type Client struct {
	file       string
	pid        int
	startedAt  float64
	endpoint   string
	token      string
	version    string
	build      string
	restarting bool
	http       *http.Client
	stale      atomic.Bool
	remote     remoteLogin
}

func (c *Client) Version() string { return c.version }

// Closing a view must not stop the host shared with other devices.
func (c *Client) Close() { c.http.CloseIdleConnections() }

type instance struct {
	URL, Token string
	PID        int
}

func readInstance(file string) (instance, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return instance{}, err
	}
	return parseInstance(data)
}

func parseInstance(data []byte) (instance, error) {
	var entry instance
	if json.Unmarshal(data, &entry) != nil || entry.Token == "" {
		return entry, errors.New("host-invalid-instance")
	}
	u, err := url.Parse(entry.URL)
	if err != nil || u.Scheme != "http" || !net.ParseIP(u.Hostname()).IsLoopback() || u.User != nil || u.Port() == "" {
		return entry, errors.New("host-invalid-endpoint")
	}
	entry.URL = "http://" + u.Host
	return entry, nil
}

// The supervisor atomically replaces host.json on restart, including when
// reusing a port. A crash may leave the old file behind until the next launch.
func (c *Client) Current() bool {
	if c.stale.Load() {
		return false
	}
	entry, err := readInstance(c.file)
	return err == nil && c.matches(entry)
}

func (c *Client) matches(entry instance) bool {
	return entry.PID == c.pid && entry.URL == c.endpoint && entry.Token == c.token
}

func discover(ctx context.Context, file string) (*Client, error) {
	entry, err := readInstance(file)
	if err != nil {
		return nil, err
	}
	return connectInstance(ctx, file, entry, nil)
}

func connectInstance(ctx context.Context, file string, entry instance, dial func(context.Context, string, string) (net.Conn, error)) (*Client, error) {
	c := &Client{
		file:     file,
		pid:      entry.PID,
		endpoint: entry.URL,
		token:    entry.Token,
		http: &http.Client{
			Transport:     &http.Transport{DialContext: dial, IdleConnTimeout: 30 * time.Second},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	status, err := c.request(ctx, "agent-host?ping=1", nil)
	if err != nil {
		c.Close()
		return nil, err
	}
	c.version, _ = status["version"].(string)
	c.startedAt, _ = status["startedAt"].(float64)
	c.build, _ = status["build"].(string)
	c.restarting, _ = status["restarting"].(bool)
	if c.version == "" {
		c.Close()
		return nil, errors.New("host-invalid-version")
	}
	return c, nil
}

func (c *Client) headers() http.Header {
	h := make(http.Header)
	h.Set("Authorization", "Bearer "+c.token)
	return h
}

// Error messages from CLIs and gateways can contain URLs and launch credentials.
// Expose only the protocol's stable error code to the view.
func hostFailure(payload map[string]any, fallback string) error {
	detail, _ := payload["error"].(map[string]any)
	if code, _ := detail["code"].(string); code != "" {
		return errors.New(code)
	}
	return errors.New(fallback)
}

func (c *Client) request(ctx context.Context, route string, cmd map[string]any) (map[string]any, error) {
	method := http.MethodGet
	var body []byte
	if len(cmd) > 0 {
		method = http.MethodPost
		b, err := json.Marshal(cmd)
		if err != nil {
			return nil, err
		}
		body = b
	}
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint+"/dsh-go/v1/"+route, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header = c.headers()
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		c.stale.Store(true)
		return nil, errOffline
	}
	defer res.Body.Close()
	var result map[string]any
	err = json.NewDecoder(res.Body).Decode(&result)
	if res.StatusCode != http.StatusOK {
		return nil, hostFailure(result, fmt.Sprintf("host-http-%d", res.StatusCode))
	}
	if err != nil || result == nil {
		return nil, errors.New("host-invalid-response")
	}
	return result, nil
}

type DSHStatus struct {
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	Managed   bool   `json:"managed"`
	Version   string `json:"version"`
	Port      int    `json:"port"`
	Token     string `json:"-"`
}

func (c *Client) DSH(ctx context.Context, action string) (DSHStatus, error) {
	var cmd map[string]any
	switch action {
	case "":
	case "start", "stop", "restart", "install":
		cmd = map[string]any{"action": action}
	default:
		return DSHStatus{}, errors.New("bad-request")
	}
	data, err := c.request(ctx, "dsh", cmd)
	if err != nil {
		return DSHStatus{}, err
	}
	var status DSHStatus
	status.Installed, _ = data["installed"].(bool)
	status.Running, _ = data["running"].(bool)
	status.Managed, _ = data["managed"].(bool)
	status.Version, _ = data["version"].(string)
	status.Token, _ = data["token"].(string)
	port, _ := data["port"].(float64)
	status.Port = int(port)
	if status.Running && (status.Token == "" || status.Port <= 0 || status.Port > 65535 || float64(status.Port) != port) {
		return DSHStatus{}, errors.New("dsh-invalid-endpoint")
	}
	return status, nil
}

func pick(object any, keys ...string) map[string]any {
	data, ok := object.(map[string]any)
	if !ok {
		return nil
	}
	selected := make(map[string]any, len(keys))
	for _, key := range keys {
		if v, ok := data[key]; ok {
			selected[key] = v
		}
	}
	return selected
}

func (c *Client) Gateway(ctx context.Context, command map[string]any) (map[string]any, error) {
	state, err := c.request(ctx, "gateway", command)
	if err != nil {
		return nil, err
	}
	view := pick(state, "v", "id", "name", "listening", "port", "addresses", "firewall")
	view["relay"] = pick(state["relay"], "enabled", "url", "hasToken", "status")
	view["pairing"] = pick(state["pairing"], "expires")
	// The one-time pairing URL belongs only to the explicit QR request.
	if command["action"] == "pair" {
		view["pairing"] = pick(state["pairing"], "expires", "link")
	}
	devices, _ := state["devices"].([]any)
	for i, device := range devices {
		devices[i] = pick(device, "id", "name", "platform", "kind", "online", "path", "lastSeen")
	}
	view["devices"] = devices
	return view, nil
}
