package account

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type memory struct{ data []byte }

func (m *memory) Read() ([]byte, error)   { return bytes.Clone(m.data), nil }
func (m *memory) Write(data []byte) error { m.data = bytes.Clone(data); return nil }
func (m *memory) Delete() error           { m.data = nil; return nil }

func issue() tokens {
	return tokens{rand.Text(), time.Now().Add(2 * time.Hour).UnixMilli(), rand.Text(), time.Now().Add(24 * time.Hour).UnixMilli()}
}
func reply(w http.ResponseWriter, data any) { _ = json.NewEncoder(w).Encode(data) }

func TestLoginAndTrust(t *testing.T) {
	ctx := t.Context()
	store := &memory{}
	a := &Account{Store: store}
	accountToken, password := rand.Text(), rand.Text()
	tokens := issue()
	_, peerKey, _ := newDevice()
	key := base64.RawURLEncoding.EncodeToString(peerKey.PublicKey().Bytes())
	var discovery, forbidden atomic.Int32
	var registered atomic.Value
	var changed atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.String(), password) || r.URL.RawQuery != "" && !strings.Contains(r.URL.RawQuery, "connection_id") {
			t.Error("unexpected credentials in URL")
		}
		switch r.URL.Path {
		case "/api/v1/auth/login":
			var input struct{ Email, Password string }
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&input) != nil || input.Email != "user@example.test" || input.Password != password {
				t.Error("bad login request")
			}
			reply(w, map[string]string{"token": accountToken, "account": "tester"})
			return
		case "/api/v1/devices/register":
			var input struct {
				V      int
				Device descriptor
			}
			if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+accountToken || json.NewDecoder(r.Body).Decode(&input) != nil || input.V != 1 || input.Device.Role != "client" || len(input.Device.DeviceID) != 36 || input.Device.DeviceID[14] != '7' || fingerprint(input.Device.IdentityKey) == "" {
				t.Error("bad registration")
			}
			registered.Store(input.Device.IdentityKey)
			reply(w, tokens)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+tokens.Access {
			t.Error("wrong authorization")
		}
		switch r.URL.Path {
		case "/api/v1/devices":
			reply(w, map[string]any{"items": []descriptor{{DeviceID: "peer", MembershipID: "membership", Role: "host"}, {Role: "client"}}})
		case "/api/v1/devices/peer":
			identity := key
			if changed.Load() {
				identity = base64.RawURLEncoding.EncodeToString(make([]byte, 32))
			}
			reply(w, map[string]any{"deviceId": "peer", "role": "host", "identityKey": identity, "membershipId": "membership", "name": "Office", "platform": "linux"})
		case "/api/v1/devices/peer/presence":
			reply(w, map[string]any{"deviceId": "peer", "online": true})
		case "/api/v1/routing/hosts/peer":
			discovery.Add(1)
			if r.Header.Get("Cache-Control") != "no-store" {
				t.Error("cached discovery")
			}
			reply(w, map[string]any{"lane": "pro", "apiBaseUrl": "https://" + r.Host, "deviceWsUrl": "wss://" + r.Host + "/ws/v1/connect"})
		case "/api/v1/turn/credentials":
			if r.URL.Query().Get("connection_id") != "one / two" {
				t.Error("bad ICE ID")
			}
			reply(w, map[string]any{"iceServers": []any{map[string]any{"urls": "stun:rtc.example.test"}, map[string]any{"urls": []string{"turn:rtc.example.test"}}}})
		case "/api/v1/device-memberships/peer":
			forbidden.Add(1)
			w.WriteHeader(http.StatusForbidden)
			reply(w, map[string]string{"code": "AUTH_INVALID"})
		case "/api/v1/devices/self":
			if r.Method != "DELETE" {
				t.Error("wrong revoke request")
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Error("unexpected request")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	a.transport = server.Client().Transport
	if err := a.Login(ctx, server.URL, "tablet", " user@example.test ", password); err != nil {
		t.Fatal(err)
	}
	s, err := a.Status()
	if err != nil || s.Account != "tester" || s.Provider != "password" {
		t.Fatal("missing state")
	}
	safe, _ := json.Marshal(s)
	if bytes.Contains(store.data, []byte(password)) || bytes.Contains(store.data, []byte(accountToken)) || bytes.Contains(safe, []byte(tokens.Access)) {
		t.Fatal("unexpected persistence")
	}
	list, err := a.Hosts(ctx)
	if err != nil || len(list) != 1 || !list[0].Online || list[0].Trust != "unpinned" || list[0].Fingerprint != fingerprint(key) {
		t.Fatal("wrong listing", err)
	}
	if _, err = a.ConnectConfig(ctx, "peer", ""); err == nil || discovery.Load() != 0 {
		t.Fatal("connected without confirmation")
	}
	cfg, err := a.ConnectConfig(ctx, "peer", list[0].Fingerprint)
	if err != nil || cfg.Server != server.URL || cfg.Gateway != server.URL || cfg.HostID != "peer" || cfg.Token != tokens.Access || cfg.DeviceID != s.DeviceID || base64.RawURLEncoding.EncodeToString(cfg.DeviceKey.Public) != registered.Load() || !bytes.Equal(cfg.HostKey, peerKey.PublicKey().Bytes()) {
		t.Fatal("invalid wire configuration", err)
	}
	if ice, err := cfg.ICE(ctx, "one / two"); err != nil || len(ice) != 2 {
		t.Fatal("turn", err)
	}
	restored := Account{Store: store, transport: a.transport}
	if _, err = restored.ConnectConfig(ctx, "peer", "different"); err == nil {
		t.Fatal("accepted incorrect confirmation")
	}
	if next, err := restored.ConnectConfig(ctx, "peer", ""); err != nil || next.Fingerprint != list[0].Fingerprint {
		t.Fatal("missing trusted fingerprint", err)
	}
	if err = restored.Forget(ctx, "peer", s.DeviceID, true); err == nil || forbidden.Load() != 1 {
		t.Fatal("replayed a 403 or ignored refusal")
	}
	changed.Store(true)
	list, err = restored.Hosts(ctx)
	if err != nil || list[0].Trust != "keyChanged" || list[0].Pinned != cfg.Fingerprint {
		t.Fatal("lost pin", err)
	}
	if _, err = restored.ConnectConfig(ctx, "peer", list[0].Fingerprint); !errors.Is(err, errChanged) || discovery.Load() != 2 {
		t.Fatal("changed identity passed trust check", err)
	}
	if ok, err := restored.Logout(ctx); err != nil || !ok {
		t.Fatal("logout", err)
	}
	if state, err := a.Status(); err != nil || state.DeviceID != "" || bytes.Contains(store.data, []byte(tokens.Refresh)) {
		t.Fatal("stale login after logout")
	}
	if _, err = cfg.ICE(ctx, "stale"); !errors.Is(err, errAuth) {
		t.Fatal("stale ICE authorization")
	}
}

func signedAccount(t *testing.T, server string) (*Account, *login) {
	t.Helper()
	device, key, err := newDevice()
	if err != nil {
		t.Fatal(err)
	}
	owner := &login{State{server, "tester", device, "phone", "password"}, issue(), key.Bytes()}
	a := &Account{Store: &memory{}}
	if err = a.write(record{Current: owner}); err != nil {
		t.Fatal(err)
	}
	return a, owner
}

func TestRotationOwnership(t *testing.T) {
	for _, op := range []string{"coalesce", "logout", "refused", "retryable"} {
		t.Run(op, func(t *testing.T) {
			ctx := t.Context()
			entered, release := make(chan struct{}), make(chan struct{})
			var calls atomic.Int32
			rotated := issue()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/auth/refresh":
					if calls.Add(1) == 1 {
						close(entered)
						<-release
					}
					switch op {
					case "refused":
						w.WriteHeader(401)
					case "retryable":
						w.WriteHeader(429)
						reply(w, map[string]string{"code": "DEVICE_REVOKED"})
					default:
						reply(w, rotated)
					}
				case "/api/v1/devices/self":
					w.WriteHeader(204)
				default:
					t.Error("unexpected request")
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			a, old := signedAccount(t, server.URL)
			done := make(chan error, 8)
			for range 8 {
				go func() { done <- a.Refresh(ctx, old.DeviceID, old.Tokens.Access) }()
			}
			<-entered
			if op == "logout" {
				if _, err := a.Logout(ctx); err != nil {
					t.Error(err)
				}
			}
			close(release)
			for range 8 {
				err := <-done
				if (op == "coalesce") != (err == nil) {
					t.Fatal("unexpected refresh completion", err)
				}
			}
			if op != "retryable" && calls.Load() != 1 {
				t.Fatal("rotating token reused")
			}
			result, err := a.current()
			if err != nil {
				t.Fatal(err)
			}
			switch op {
			case "coalesce":
				if result == nil || result.Tokens != rotated {
					t.Fatal("rotation lost")
				}
			case "retryable":
				if result == nil || result.Tokens != old.Tokens {
					t.Fatal("throttling lost credentials")
				}
			default:
				if result != nil {
					t.Fatal("stale authorization restored")
				}
			}
		})
	}
}

func TestRegistrationDoesNotReplay429(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(429)
		reply(w, map[string]any{"error": map[string]string{"code": "DEVICE_REVOKED"}})
	}))
	defer server.Close()
	a := Account{Store: &memory{}}
	err := a.register(context.Background(), server.URL, "phone", "tester", rand.Text(), "password")
	if err == nil || err.Error() != "RATE_LIMITED" || calls.Load() != 1 {
		t.Fatal("unexpected replay", err)
	}
}
