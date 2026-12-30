// Package dsh implements the authenticated HTTP and Remote mux protocols of dsh web.
package dsh

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote"
)

type object = map[string]any

type Client struct {
	tunnel *remote.Session
	paired bool
	base   string
	cookie *http.Cookie
	http   *http.Client
	life   context.Context
	cancel context.CancelFunc

	mu          sync.Mutex
	pluginMu    sync.Mutex
	panelCopy   NativePanelCopy
	mux         *mux
	routes      map[string]subagent
	rooms       map[string]roomHint
	foregrounds map[string]*notesForeground
	search      searchCache
	listRead    uint64
	listApplied uint64
	starters    starterScope
}

type HTTPError struct {
	Status int
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("DSH HTTP %d %s", e.Status, http.StatusText(e.Status))
}

type RemoteError struct {
	Code          string
	Message       string
	endpoint      string
	createRefused bool
	promptRefused bool
	retryable     bool
	missingPreset string
}

func (e *RemoteError) Error() string {
	return e.Code + ": " + e.Message
}

// Missing endpoints may hide an optional UI. A permission denial or a
// different unavailable endpoint remains visible to the caller.
func EndpointAbsent(err error, method string) bool {
	if httpErr, ok := errors.AsType[*HTTPError](err); ok {
		return httpErr.Status == http.StatusNotFound
	}
	if refusal, ok := errors.AsType[*remote.Refused](err); ok {
		return refusal.Endpoint == method
	}
	remote, ok := errors.AsType[*RemoteError](err)
	return ok && remote.Code == "gateway/invocation-unavailable" && remote.endpoint == method
}

var errProtocol = errors.New("dsh/invalid-response")

// Login keeps the cookie private to the same mount and never follows a redirect,
// including the successful login redirect. The launch URL is never stored.
func Login(ctx context.Context, baseURL, token string) (*Client, error) {
	return LoginWithDialer(ctx, baseURL, token, nil)
}

// Pairing forwards HTTP with the Host's cookie, but does not grant access
// to owner-only plugin channels.
func LoginPaired(ctx context.Context, baseURL, token string, dial func(context.Context, string, string) (net.Conn, error)) (*Client, error) {
	c, err := LoginWithDialer(ctx, baseURL, token, dial)
	if err != nil {
		return nil, err
	}
	c.paired = true
	return c, nil
}

// A forwarded connection must keep the Host authority that minted its cookie.
func LoginWithDialer(ctx context.Context, baseURL, token string, dial func(context.Context, string, string) (net.Conn, error)) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || token == "" {
		return nil, errors.New("dsh/invalid-login")
	}
	base := strings.TrimRight(u.String(), "/")
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if dial != nil {
		transport.Proxy = nil
		transport.DialContext = dial
	}
	client := &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       30 * time.Second,
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/?token="+url.QueryEscape(token), nil)
	if err != nil {
		return nil, errors.New("dsh/invalid-login")
	}
	res, err := client.Do(req)
	if err != nil {
		// net/url.Error includes the token-bearing URL.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("dsh/login-unreachable")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusFound && res.StatusCode != http.StatusSeeOther {
		return nil, &HTTPError{res.StatusCode}
	}
	for _, cookie := range res.Cookies() {
		if strings.HasPrefix(cookie.Name, "dsh-auth-") && cookie.Value != "" {
			life, cancel := context.WithCancel(context.Background())
			return &Client{base: base, cookie: cookie, http: client, life: life, cancel: cancel}, nil
		}
	}
	return nil, errors.New("dsh/login-missing-cookie")
}

func (c *Client) Close() {
	c.cancel()
	if c.http != nil {
		c.http.CloseIdleConnections()
	}
}

func uuid() string {
	var id [16]byte
	rand.Read(id[:])
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}

var segment = regexp.MustCompile(`^[A-Za-z0-9_$.-]+$`)

func validEndpoint(method string) bool {
	for _, s := range strings.Split(method, "/") {
		if s == "." || s == ".." || !segment.MatchString(s) {
			return false
		}
	}
	return true
}

func (c *Client) request(ctx context.Context, method, path string, body any) (*http.Response, error) {
	return c.requestWith(ctx, c.http, method, path, body)
}

func (c *Client) requestWith(ctx context.Context, client *http.Client, method, path string, body any) (*http.Response, error) {
	if c.tunnel != nil {
		return nil, remote.ErrUnsupported
	}
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return nil, errors.New("dsh/invalid-request")
	}
	if r != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.AddCookie(c.cookie)
	return client.Do(req)
}

func (c *Client) scoped(ctx context.Context) (context.Context, func()) {
	child, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(c.life, cancel)
	if c.life.Err() != nil {
		cancel()
	}
	return child, func() { stop(); cancel() }
}

func (c *Client) Call(ctx context.Context, method string, args map[string]any) (any, error) {
	if !validEndpoint(method) {
		return nil, errors.New("dsh/invalid-endpoint")
	}
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	if args == nil {
		args = object{}
	}
	client := c.http
	if c.tunnel == nil && method == "commands/execute" && CommandName(str(args["line"])) == "compact" {
		// The Host uses the lifetime of this request to cancel compaction.
		extended := *client
		extended.Timeout = 30 * time.Minute
		client = &extended
	}
	if c.tunnel != nil {
		result, err := c.tunnel.Invoke(ctx, method, args)
		if err != nil {
			return nil, err
		}
		switch result["ok"] {
		case true:
			return result["value"], nil
		case false:
			return nil, callRejection(method, args, result)
		default:
			return nil, errProtocol
		}
	}
	id := uuid()
	res, err := c.requestWith(ctx, client, http.MethodPost, "/api/"+method, object{
		"type": "client-request", "rpcId": id, "method": method, "payload": object{"args": args},
	})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, &HTTPError{res.StatusCode}
	}
	var envelope object
	contentType, params, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if contentType == "multipart/form-data" {
		envelope, err = binaryResponse(res.Body, params["boundary"])
	} else {
		err = json.NewDecoder(res.Body).Decode(&envelope)
	}
	if err != nil || envelope["type"] != "server-response" {
		return nil, errProtocol
	}
	result := obj(envelope["result"])
	if result["ok"] == false {
		// Preserve an uncorrelated gateway error for display, but never
		// use it to authorize another creation.
		if envelope["rpcId"] != id {
			return nil, remoteError(result["error"])
		}
		return nil, callRejection(method, args, result)
	}
	if result["ok"] != true || envelope["rpcId"] != id {
		return nil, errProtocol
	}
	return result["value"], nil
}

func (c *Client) Bridge(ctx context.Context, method, path string, body any) (any, error) {
	route, _, _ := strings.Cut(path, "?")
	if !strings.HasPrefix(route, "/dsh-go/v1/") || !validEndpoint(route[1:]) {
		return nil, errors.New("dsh/invalid-bridge-route")
	}
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	res, err := c.request(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	contentType, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	var value any
	if contentType == "application/json" {
		if route == "/dsh-go/v1/sessions/delete" || route == "/dsh-go/v1/sessions/deletion" {
			const maxReply = 8192
			data, readErr := io.ReadAll(io.LimitReader(res.Body, maxReply+1))
			if readErr != nil || len(data) > maxReply {
				return nil, errProtocol
			}
			err = json.Unmarshal(data, &value)
		} else {
			err = json.NewDecoder(res.Body).Decode(&value)
		}
	}
	if res.StatusCode != http.StatusOK {
		if problem := obj(value)["error"]; problem != nil {
			return nil, remoteError(problem)
		}
		return nil, &HTTPError{res.StatusCode}
	}
	if contentType != "application/json" || err != nil {
		return nil, errProtocol
	}
	return value, nil
}

func remoteError(v any) error {
	problem := obj(v)
	if str(problem["code"]) == "" {
		return errProtocol
	}
	details := obj(problem["details"])
	return &RemoteError{
		Code: str(problem["code"]), Message: str(problem["message"]),
		endpoint: str(details["endpoint"]), retryable: details["retryable"] == true,
	}
}

func obj(v any) object { m, _ := v.(object); return m }
func list(v any) []any { a, _ := v.([]any); return a }
func str(v any) string { s, _ := v.(string); return s }
func integer(v any) (int64, bool) {
	n, ok := v.(float64)
	return int64(n), ok && n == float64(int64(n))
}
