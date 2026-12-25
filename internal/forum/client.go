// Package forum implements the DSH community's Discourse client.
package forum

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const origin = "https://forum.chimneys.ai"

var (
	errInvalid     = errors.New("forum/invalid")
	errFormat      = errors.New("forum/format")
	errUnavailable = errors.New("forum/unavailable")
	errForbidden   = errors.New("forum/forbidden")
	errNotFound    = errors.New("forum/not-found")
	errExpired     = errors.New("forum/expired")
	errRejected    = errors.New("forum/rejected")
)

// The zero value is the public forum. Tests supply a fixture transport.
type Client struct {
	transport     http.RoundTripper
	key, clientID string
}

func (c Client) get(ctx context.Context, path string, params url.Values, out any) error {
	return c.send(ctx, http.MethodGet, path, params, nil, out)
}

func (c Client) send(ctx context.Context, method, path string, params, form url.Values, out any) error {
	endpoint := origin + path
	if len(params) > 0 {
		endpoint += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return errInvalid
	}
	req.Header.Set("Accept", "application/json")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if c.key != "" {
		req.Header.Set("User-Api-Key", c.key)
		req.Header.Set("User-Api-Client-Id", c.clientID)
	}
	// User-Api-Key isn't one of net/http's sensitive redirect headers.
	client := http.Client{Transport: c.transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errUnavailable // net/url errors can include the user's query
	}
	defer resp.Body.Close()
	rejected := errInvalid
	if method != http.MethodGet {
		rejected = errRejected
	}
	switch resp.StatusCode {
	case 401:
		if c.key != "" {
			return errExpired
		}
		return errForbidden
	case 403:
		return errForbidden
	case 404, 410:
		return errNotFound
	case 429:
		return errors.New("forum/rate-limited")
	case 400, 409, 422:
		return rejected
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return errUnavailable
	}
	// A page is decoded in memory, including the untrusted cooked HTML.
	const limit = 16 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return errUnavailable
	}
	if len(body) > limit {
		return errFormat
	}
	if len(body) == 0 && out == nil {
		return nil
	}
	var envelope struct {
		Errors  []json.RawMessage `json:"errors"`
		Success any               `json:"success"` // Discourse also returns "OK".
	}
	if json.Unmarshal(body, &envelope) != nil {
		return errFormat
	}
	if envelope.Success == false || (len(envelope.Errors) > 0 && envelope.Success != true) {
		return rejected
	}
	if out != nil && json.Unmarshal(body, out) != nil {
		return errFormat
	}
	return nil
}
