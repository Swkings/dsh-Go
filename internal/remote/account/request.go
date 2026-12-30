// Package account owns credentials and trusted peers for the Remote client.
package account

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const DefaultServer = "https://dsh.r2049.cn"

var (
	errOrigin  = errors.New("INVALID_SERVER")
	errInvalid = errors.New("INVALID_MESSAGE")
	errAuth    = errors.New("ACCOUNT_AUTH_REQUIRED")
	errChanged = errors.New("PEER_IDENTITY_MISMATCH")
)

// Keep the original local development exceptions, without a DNS lookup.
func private(host string) bool {
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".test")
	}
	return !ip.Is4In6() && (ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip))
}

func origin(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || strings.ContainsAny(raw, "#%\\") || strings.HasSuffix(u.Host, ":") {
		return "", errOrigin
	}
	host := strings.ToLower(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && private(host)) {
		return "", errOrigin
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return "", errOrigin
		}
		if !(u.Scheme == "https" && n == 443 || u.Scheme == "http" && n == 80) {
			host += ":" + strconv.Itoa(int(n))
		}
	}
	return u.Scheme + "://" + host, nil
}

type failure struct {
	code      string
	status    int
	retryable bool
}

func (e *failure) Error() string { return e.code }

func denied(status int, raw []byte) error {
	var body struct {
		Code  string
		Error struct {
			Code      string
			Retryable bool
		}
	}
	_ = json.Unmarshal(raw, &body)
	code := body.Error.Code
	if code == "" {
		code = body.Code
	}
	// Never expose arbitrary server messages, headers, or request URLs to Wails.
	switch code {
	case "PAIRING_NOT_FOUND", "PAIRING_CLOSED", "PAIRING_PROOF_INVALID", "PAIRING_ACCOUNT_CONFLICT",
		"PAIRING_UNSUPPORTED", "PAIRING_RESTRICTED", "PAIRING_EXPIRED", "PAIRING_IDENTITY_MISMATCH":
	case "AUTH_INVALID", "AUTH_REQUIRED", "ACCOUNT_AUTH_REQUIRED", "TOKEN_EXPIRED", "DEVICE_REVOKED", "DEVICE_NOT_FOUND", "MEMBERSHIP_REQUIRED", "DEVICE_OWNERSHIP_REQUIRED", "PEER_IDENTITY_MISMATCH", "METHOD_NOT_FOUND", "NOT_FOUND", "REQUEST_FAILED", "INVALID_MESSAGE", "RATE_LIMITED", "CONNECTION_FAILED", "HOST_OFFLINE", "INVALID_CREDENTIALS", "LOGIN_EXPIRED":
	default:
		switch status {
		case 401:
			code = "AUTH_INVALID"
		case 403:
			code = "AUTH_REQUIRED"
		case 404:
			if code == "" {
				code = "NOT_FOUND"
			} else {
				code = "DEVICE_NOT_FOUND"
			}
		case 409:
			code = "DEVICE_OWNERSHIP_REQUIRED"
		default:
			if status >= 500 {
				code = "CONNECTION_FAILED"
			} else {
				code = "INVALID_MESSAGE"
			}
		}
	}
	switch status {
	case 429:
		code = "RATE_LIMITED"
	case 405:
		code = "METHOD_NOT_FOUND"
	}
	return &failure{code, status, body.Error.Retryable || status >= 500 || status == 429}
}

func (a *Account) request(ctx context.Context, server, method, path, token string, body, out any) error {
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			return errInvalid
		}
	}
	return a.requestBytes(ctx, server, method, path, token, "", raw, out)
}

func (a *Account) requestBytes(ctx context.Context, server, method, path, token, proof string, body []byte, out any) error {
	var data io.Reader
	if body != nil {
		data = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, server+path, data)
	if err != nil || req.URL.Scheme+"://"+req.URL.Host != server {
		return errInvalid
	}
	if proof != "" {
		req.Header.Set("X-DSH-Pairing-Proof", proof)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-store")
	client := http.Client{Transport: a.transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &failure{"CONNECTION_FAILED", 0, true}
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &failure{"CONNECTION_FAILED", res.StatusCode, true}
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return denied(res.StatusCode, raw)
	}
	if out != nil && (!utf8.Valid(raw) || json.Unmarshal(raw, out) != nil) {
		return errInvalid
	}
	return nil
}
