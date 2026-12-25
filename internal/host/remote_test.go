package host

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The embedded Agent Host speaks to a loopback account fixture. A second factor
// crosses that boundary, while only "needs2fa" may be returned to Wails.
func checkRemoteClient(t *testing.T, ctx context.Context, c *Client) {
	t.Helper()
	var revocations atomic.Int32
	expiry := time.Now().Add(time.Hour).UnixMilli()
	account := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/api/v1/routing/hosts/") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch r.URL.Path {
		case "/api/v1/auth/oauth/providers":
			fmt.Fprint(w, `{"items":[{"id":"github","displayName":"GitHub","startUrl":"/api/v1/auth/start","qrStartUrl":"/api/v1/auth/qr"}]}`)
		case "/api/v1/auth/login":
			fmt.Fprint(w, `{"challenge":"local-challenge","message":"do not forward"}`)
		case "/api/v1/auth/2fa/verify":
			var payload map[string]string
			if json.NewDecoder(r.Body).Decode(&payload) != nil || payload["challenge"] != "local-challenge" {
				t.Error("challenge was not carried forward")
			}
			if payload["code"] == "123456" {
				fmt.Fprint(w, `{"token":"test-only-account-credential","account":"test@example.test"}`)
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":{"code":"AUTH_INVALID","message":"do not forward"}}`)
		case "/api/v1/devices/register", "/api/v1/devices/register-owned-role":
			fmt.Fprintf(w, `{"accessToken":"test-only-access-credential","refreshToken":"test-only-refresh-credential","accessTokenExpiresAt":%d,"refreshTokenExpiresAt":%d}`, expiry, expiry)
		case "/api/v1/devices":
			fmt.Fprint(w, `{"items":[{"deviceId":"other","role":"host","platform":"linux","name":"peer","membershipId":"test-only-membership"}]}`)
		case "/api/v1/devices/other":
			fmt.Fprint(w, `{"deviceId":"other","role":"host","platform":"linux","name":"peer","membershipId":"test-only-membership","identityKey":"test-only-identity","online":true}`)
		case "/api/v1/devices/self":
			if r.Method == http.MethodDelete {
				revocations.Add(1)
			}
			fmt.Fprint(w, `{}`)
		case "/ws/v1/connect":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			t.Error("unexpected remote route", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer account.Close()
	providers, err := c.Remote(ctx, map[string]any{"action": "providers", "serverUrl": account.URL})
	if err != nil {
		t.Fatal(err)
	}
	if list := providers["providers"].([]any); len(list) != 1 || list[0].(map[string]any)["supportsQrLogin"] != true {
		t.Fatal("missing QR login provider")
	}
	password := map[string]any{
		"action": "login-password", "email": "test@example.test", "password": "local-only", "serverUrl": account.URL,
	}
	data, err := c.Remote(ctx, password)
	if err != nil || len(data) != 1 || data["needs2fa"] != true {
		t.Fatal("expected isolated challenge response", err)
	}
	second := map[string]any{"action": "login-2fa", "code": "000000", "challengeToken": "untrusted"}
	if _, err := c.Remote(ctx, second); err == nil || err.Error() != "AUTH_INVALID" {
		t.Fatal("remote rejection must retain only the stable code", err)
	}
	if _, err := c.Remote(ctx, map[string]any{"action": "cancel-2fa"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Remote(ctx, second); err == nil || err.Error() != "remote-no-challenge" {
		t.Fatal("stale challenge accepted", err)
	}
	if _, err := c.Remote(ctx, password); err != nil {
		t.Fatal(err)
	}
	state, err := c.Remote(ctx, map[string]any{"action": "login-2fa", "code": "123456"})
	if err != nil || state["signedIn"] != true || state["hostOnly"] != false {
		t.Fatal("expected both remote roles", err)
	}
	state, err = c.Remote(ctx, map[string]any{"action": "refresh-hosts"})
	hosts, _ := state["hosts"].([]any)
	if err != nil || len(hosts) != 1 || pick(hosts[0], "online")["online"] != true {
		t.Fatal("missing remote peer", err)
	}
	raw, err := json.Marshal(state)
	if err != nil || strings.Contains(string(raw), "test-only-") {
		t.Fatal("remote credentials or identity metadata crossed the binding")
	}
	state, err = c.Remote(ctx, map[string]any{"action": "logout"})
	if err != nil || state["signedIn"] != false || revocations.Load() != 2 {
		t.Fatal("both role revocations required", err)
	}
}
