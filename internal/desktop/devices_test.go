package desktop

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func authenticatedHost(t *testing.T, handler http.HandlerFunc) *Service {
	t.Helper()
	credential := rand.Text()
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			if r.URL.Query().Get("token") != credential {
				t.Error("invalid bearer exchange")
			}
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: credential})
			w.WriteHeader(http.StatusSeeOther)
			return
		}
		if cookie, err := r.Cookie("dsh-auth-test"); err != nil || cookie.Value != credential {
			t.Error("missing session")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		handler(w, r)
	}))
	t.Cleanup(host.Close)
	s := New(nil)
	if _, err := s.Connect(t.Context(), host.URL+"/?token="+url.QueryEscape(credential)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Disconnect)
	return s
}

func TestLoginDevices(t *testing.T) {
	type obj = map[string]any
	var mutations atomic.Int32
	s := authenticatedHost(t, func(w http.ResponseWriter, r *http.Request) {
		var request obj
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		var value obj
		switch request["method"] {
		case "deviceHub/list":
			value = obj{"hostId": "host", "currentDeviceId": "current", "pollIntervalMs": 30000, "devices": []obj{
				{"id": "current", "kind": "browser", "states": []any{}, "secure": true},
				{"id": "other", "kind": "browser", "states": []obj{{"source": "dsh/gateway", "status": "live", "streamId": "private"}}, "secure": false, "attributes": obj{"private": true}},
			}}
		case "deviceHub/requestLogout":
			mutations.Add(1)
			value = obj{"status": "failed", "deviceId": "other", "issuers": []obj{{"issuer": "local", "state": "partial", "details": "private"}}}
		default:
			t.Error("unexpected method")
		}
		json.NewEncoder(w).Encode(obj{"type": "server-response", "rpcId": request["rpcId"], "result": obj{"ok": true, "value": value}})
	})
	owners, err := s.Logins(t.Context())
	if err != nil || len(owners.Devices) != 2 || !owners.Devices[0].Current || !owners.Devices[1].Live {
		t.Fatal("device projection", err)
	}
	if _, err = s.LogoutDevice(t.Context(), "host", "current"); err == nil {
		t.Fatal("current device targeted")
	}
	if _, err = s.LogoutDevice(t.Context(), "retired", "other"); err == nil {
		t.Fatal("stale host targeted")
	}
	receipt, err := s.LogoutDevice(t.Context(), owners.HostID, "other")
	if err != nil || receipt.Status != "failed" || receipt.Issuers[0].State != "partial" || mutations.Load() != 1 {
		t.Fatal("issuer refusal lost or replayed", err)
	}
	data, _ := json.Marshal([]any{owners, receipt})
	if strings.Contains(string(data), "private") {
		t.Fatal("private device metadata crossed the binding")
	}
}

func TestLoginAvailability(t *testing.T) {
	for _, row := range []struct {
		code, endpoint string
		missing        bool
	}{
		{"gateway/invocation-unavailable", "deviceHub/list", true},
		{"gateway/invocation-unavailable", "other", false},
		{"METHOD_NOT_ALLOWED", "deviceHub/list", false},
	} {
		s := authenticatedHost(t, func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{"type": "server-response", "result": map[string]any{
				"ok": false, "error": map[string]any{"code": row.code, "message": "private", "details": map[string]string{"endpoint": row.endpoint}},
			}})
		})
		devices, err := s.Logins(t.Context())
		if devices != nil || (err == nil) != row.missing || err != nil && strings.Contains(err.Error(), "private") {
			t.Fatal("wrong optional device behavior")
		}
	}
}

func TestEngineDevices(t *testing.T) {
	base, token := testengine.Start(t)
	s := New(nil)
	defer s.Disconnect()
	if _, err := s.Connect(t.Context(), base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal(err)
	}
	directory, err := s.Logins(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if directory == nil || len(directory.Devices) == 0 {
		t.Fatal("missing login directory")
	}
	team, err := s.Bots(t.Context())
	if err != nil || team.Availability != "missing" {
		t.Fatal("DS Bot should be absent from the isolated stock profile", err)
	}
}
