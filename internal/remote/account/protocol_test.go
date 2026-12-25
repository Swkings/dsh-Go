package account

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestOrigin(t *testing.T) {
	for _, host := range []string{"localhost", "host.local", "host.test", "127.0.0.2", "169.254.0.1", "100.64.0.1", "10.2.3.4", "[fd12::1]", "[fea0::1]", "[::1]"} {
		local := "http://" + host + ":8000"
		if got, err := origin(local + "/"); err != nil || got != local {
			t.Fatal("rejected local origin", host)
		}
	}
	for _, unsafe := range []string{"https://user@server", "https://server?", "https://server/#frag", "http://example.org", "https://server/api", "http://[::ffff:127.0.0.1]", "http://[2001:db8::1]", "http://100.128.0.1", "http://10.0.0.256", "https://server:65536", "https://server:0"} {
		if _, err := origin(unsafe); err == nil {
			t.Error("accepted unsafe origin", unsafe)
		}
	}
	if base, err := origin("Example.COM:443/"); err != nil || base != "https://example.com" {
		t.Fatal("origin normalization", err)
	}
}

func TestRoute(t *testing.T) {
	const main = "https://accounts.example:9443"
	const gateway = "https://edge.example:8443"
	const socket = "wss://edge.example:8443/ws/v1/connect"
	for _, body := range []map[string]any{{"lane": "standard"}, {"lane": "standard", "apiBaseUrl": main}} {
		if result, err := route(main, body); err != nil || result != main {
			t.Error("legacy route refused", err)
		}
	}
	shared := map[string]any{"lane": "standard", "gatewayId": "opaque / id", "apiBaseUrl": gateway, "deviceWsUrl": socket}
	if result, err := route(main, shared); err != nil || result != gateway {
		t.Fatal("wrong gateway", err)
	}
	for _, bad := range []map[string]any{
		{"lane": "standard", "gatewayId": "x"}, {"lane": "pro"},
		{"lane": "standard", "apiBaseUrl": gateway},
		{"lane": "pro", "apiBaseUrl": gateway, "deviceWsUrl": socket, "gatewayId": "x"},
		{"lane": "pro", "apiBaseUrl": gateway, "deviceWsUrl": socket + "?query"},
		{"lane": "pro", "apiBaseUrl": gateway + "/", "deviceWsUrl": socket},
		{"lane": "standard", "apiBaseUrl": "http://localhost", "deviceWsUrl": "ws://localhost/ws/v1/connect"},
		{"lane": "pro", "apiBaseUrl": gateway, "deviceWsUrl": "wss://accounts.example:9443/ws/v1/connect"},
	} {
		if _, err := route(main, bad); err == nil {
			t.Fatal("accepted mismatched route")
		}
	}
}

func TestGatewayLegacy404Only(t *testing.T) {
	var legacy atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		if !legacy.Load() {
			reply(w, map[string]string{"code": "DEVICE_NOT_FOUND"})
		}
	}))
	defer server.Close()
	a, s := signedAccount(t, server.URL)
	if _, err := a.discover(t.Context(), s, "peer"); err == nil || err.Error() != "DEVICE_NOT_FOUND" {
		t.Error("lost authorization response")
	}
	legacy.Store(true)
	if got, err := a.discover(t.Context(), s, "peer"); err != nil || got != server.URL {
		t.Fatal("missing legacy fallback", err)
	}
}

func TestQRLogin(t *testing.T) {
	for _, kind := range []string{"success", "cancel", "redirect", "badProvider", "badUrl"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var registrations, redirects atomic.Int32
			code, access := rand.Text(), rand.Text()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/auth/oauth/providers":
					if kind == "redirect" {
						http.Redirect(w, r, "/unexpected", 302)
						return
					}
					path := "/api/v1/auth/oauth/qr/start?provider=site"
					if kind == "badProvider" {
						path = "/api/v1/auth/%2e%2e/devices/self"
					}
					reply(w, map[string]any{"items": []any{map[string]string{"id": "site", "displayName": "Example", "startUrl": "/api/v1/auth/oauth/start", "qrStartUrl": path}}})
				case "/api/v1/auth/oauth/qr/start":
					scan := "http://" + r.Host + "/login"
					if kind == "badUrl" {
						scan = "https://different.example/login"
					}
					reply(w, map[string]any{"qrId": code, "scanUrl": scan, "expiresIn": 300, "provider": "site"})
				case "/api/v1/auth/oauth/qr/" + code:
					reply(w, map[string]string{"status": "complete", "token": access})
				case "/api/v1/auth/me":
					if r.Header.Get("Authorization") != "Bearer "+access {
						t.Error("wrong QR profile authorization")
					}
					if kind == "cancel" {
						cancel()
					}
					reply(w, map[string]string{"account": "tester"})
				case "/api/v1/devices/register":
					registrations.Add(1)
					reply(w, issue())
				default:
					redirects.Add(1)
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			a := Account{Store: &memory{}}
			qr, err := a.StartQR(ctx, server.URL, "tablet", "site")
			if kind == "success" || kind == "cancel" {
				if err != nil || qr.ID == code || strings.Contains(qr.URL, access) {
					t.Fatal("bad QR session", err)
				}
				err = a.AwaitQR(ctx, qr.ID)
				if _, again := a.current(); again != nil {
					t.Error(again)
				}
				if second := a.AwaitQR(ctx, qr.ID); !errors.Is(second, errExpired) {
					t.Error("poll replayed")
				}
			}
			state, _ := a.Status()
			if kind == "success" {
				if err != nil || state.Account != "tester" || state.Provider != "site" || registrations.Load() != 1 {
					t.Fatal("QR sign in", err)
				}
			} else if err == nil || state.DeviceID != "" || registrations.Load() != 0 || redirects.Load() != 0 {
				t.Fatal("unauthorized registration", err)
			}
		})
	}
}

func TestRejectedBodyIsNotForwarded(t *testing.T) {
	private := rand.Text()
	err := denied(403, []byte(`{"error":{"code":"`+private+`","message":"`+private+`"}}`))
	if strings.Contains(err.Error(), private) {
		t.Fatal("server details escaped")
	}
}

func TestCancelDoesNotDropRotatedCredentials(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var requests atomic.Int32
	next := issue()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			close(entered)
			<-release
		}
		reply(w, next)
	}))
	defer server.Close()
	a, owner := signedAccount(t, server.URL)
	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan error, 1)
	go func() { result <- a.Refresh(ctx, owner.DeviceID, owner.Tokens.Access) }()
	<-entered
	cancel()
	err := <-result
	close(release)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err = a.Refresh(t.Context(), owner.DeviceID, owner.Tokens.Access); err != nil {
		t.Fatal(err)
	}
	current, err := a.current()
	if err != nil || current == nil || current.Tokens != next || requests.Load() != 1 {
		t.Fatal("lost result of in-flight refresh")
	}
}
