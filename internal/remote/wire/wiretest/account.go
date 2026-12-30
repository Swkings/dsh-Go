package wiretest

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type Account struct {
	Password, Token, Refresh string
	Discoveries              atomic.Int32
	Revoked                  atomic.Bool
	ClientPlatform           atomic.Value
}

// AddAccount exercises the issued client identity on this same signaling server.
func (server *Server) AddAccount(t *testing.T) *Account {
	t.Helper()
	user := &Account{Password: rand.Text(), Token: rand.Text(), Refresh: rand.Text()}
	auth := func(bearer string, reply func(*http.Request) any) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.URL.RawQuery != "" || bearer != "" && r.Header.Get("Authorization") != "Bearer "+bearer {
				t.Error("unexpected authorization or query")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(reply(r))
		}
	}
	server.Mux.HandleFunc("POST /api/v1/auth/login", auth("", func(r *http.Request) any {
		var body struct{ Email, Password string }
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Email != "user@example.test" || body.Password != user.Password {
			t.Error("invalid credential request")
		}
		return object{"account": "integration", "token": user.Token}
	}))
	server.Mux.HandleFunc("POST /api/v1/auth/refresh", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	server.Mux.HandleFunc("POST /api/v1/devices/register", auth(user.Token, func(r *http.Request) any {
		var body struct {
			V      int
			Device struct{ DeviceID, IdentityKey, Name, Role, Platform string }
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.V != 1 || body.Device.Role != "client" || body.Device.Name != "Test device" || body.Device.DeviceID == "" || body.Device.IdentityKey == "" {
			t.Error("invalid device descriptor")
			return nil
		}
		user.ClientPlatform.Store(body.Device.Platform)
		server.SetClient(body.Device.DeviceID, body.Device.IdentityKey)
		return object{"accessToken": server.Config.Token, "accessTokenExpiresAt": time.Now().Add(time.Hour).UnixMilli(),
			"refreshToken": user.Refresh, "refreshTokenExpiresAt": time.Now().Add(24 * time.Hour).UnixMilli()}
	}))
	host := object{"deviceId": server.HostID, "membershipId": "member", "name": "Fixture", "platform": "linux", "role": "host", "identityKey": server.HostIdentityKey, "online": true}
	server.Mux.HandleFunc("GET /api/v1/devices", auth(server.Config.Token, func(*http.Request) any { return object{"items": []object{host}} }))
	server.Mux.HandleFunc("GET /api/v1/devices/"+server.HostID, auth(server.Config.Token, func(*http.Request) any { return host }))
	server.Mux.HandleFunc("GET /api/v1/routing/hosts/"+server.HostID, auth(server.Config.Token, func(*http.Request) any {
		user.Discoveries.Add(1)
		return object{"lane": "standard", "apiBaseUrl": server.URL, "deviceWsUrl": strings.Replace(server.URL, "http", "ws", 1) + "/ws/v1/connect"}
	}))
	server.Mux.HandleFunc("GET /api/v1/turn/credentials", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+server.Config.Token || r.URL.Query().Get("connection_id") == "" {
			t.Error("invalid ICE authorization")
		}
		_ = json.NewEncoder(w).Encode(object{"iceServers": []any{}})
	})
	server.Mux.HandleFunc("DELETE /api/v1/devices/self", auth(server.Config.Token, func(*http.Request) any { user.Revoked.Store(true); return object{} }))
	return user
}
