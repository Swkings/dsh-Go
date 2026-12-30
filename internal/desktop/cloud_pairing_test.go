package desktop

import (
	"bytes"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote/wire/wiretest"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

// Only the pairing authority is a loopback fixture. Use its newly registered
// client key with the real Node HostTunnel and isolated DSH process.
func TestCloudPairingEngine(t *testing.T) {
	base, token := testengine.Start(t)
	server := wiretest.Start(t, base, token, true)
	user := server.AddAccount(t)
	service := New(func(string, any) {})
	defer service.ServiceShutdown()
	store := new(memoryStore)
	service.cloud.Store = store
	ctx := t.Context()
	type object = map[string]any
	serverKey, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	var ticketBytes [32]byte
	rand.Read(ticketBytes[:])
	ticket := enc(ticketBytes[:])
	session := "01234567-890a-bcde-f012-3456789abcde"
	path := "/api/v1/device-pairing/sessions/" + session + "/"
	expires := time.Now().Add(3 * time.Minute)
	host := object{"deviceId": server.HostID, "role": "host", "identityKey": server.HostIdentityKey, "name": "Fixture", "platform": "linux"}
	server.Mux.HandleFunc("GET /api/v1/auth/oauth/providers", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(object{"items": []any{}, "capabilities": object{"devicePairing": "dsh-pairing-v1", "devicePairingQr": "fragment-ticket-v1"}})
	})
	server.Mux.HandleFunc("POST /api/v1/device-pairing/resolve", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		if json.NewDecoder(r.Body).Decode(&in) != nil || len(in) != 1 || in["ticket"] != ticket || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected resolve request")
		}
		json.NewEncoder(w).Encode(object{"v": 1, "host": host, "sessionId": session, "expiresAt": expires.UnixMilli(), "scanSecret": ticket, "serverPublicKey": enc(serverKey.PublicKey().Bytes())})
	})
	var mu sync.Mutex
	var mobile map[string]string
	var first []byte
	var polls int
	server.Mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		raw, _ := io.ReadAll(r.Body)
		isClaim := r.URL.Path == path+"claim"
		if isClaim {
			var req struct {
				ScanSecret string
				Device     map[string]string
			}
			if json.Unmarshal(raw, &req) != nil || req.ScanSecret != ticket || req.Device["role"] != "client" || req.Device["name"] != "Test device" {
				t.Error("invalid device claim")
				return
			}
			mobile = req.Device
		} else if r.URL.Path != path+"mobile/status" || string(raw) != "{}" {
			t.Error("unexpected pairing action")
			return
		}
		pub, _ := base64.RawURLEncoding.DecodeString(mobile["identityKey"])
		peer, err := ecdh.X25519().NewPublicKey(pub)
		if err != nil {
			t.Error("missing device public key")
			return
		}
		secret, err := serverKey.ECDH(peer)
		if err != nil {
			t.Error("invalid public key")
			return
		}
		key, _ := hkdf.Key(sha256.New, secret, []byte(session), "dsh-pairing-v1/mobile", 32)
		mac := hmac.New(sha256.New, key)
		fmt.Fprintf(mac, "POST\n%s\n%x", r.URL.Path, sha256.Sum256(raw))
		if r.Header.Get("X-DSH-Pairing-Proof") != enc(mac.Sum(nil)) || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "" {
			t.Error("invalid proof or unexpected credentials")
			return
		}
		if isClaim {
			if first == nil {
				first = raw
				w.WriteHeader(503)
				return
			}
			if !bytes.Equal(raw, first) {
				t.Error("claim changed on retry")
			}
			server.SetClient(mobile["deviceId"], mobile["identityKey"])
			json.NewEncoder(w).Encode(object{"state": "claimed", "verificationCode": "00012345", "expiresAt": expires.UnixMilli()})
			return
		}
		polls++
		if polls == 1 {
			w.WriteHeader(429)
			return
		}
		out := object{"v": 1, "sessionId": session, "host": host, "mobile": mobile, "state": "approved", "recoverUntil": expires.Add(5 * time.Minute).UnixMilli()}
		if polls >= 3 {
			out["state"] = "completed"
			out["credentials"] = object{"device": mobile, "account": "integration", "accountKind": "device_only", "inboundOnly": false, "pairingRestricted": true, "tokens": object{
				"accessToken": server.Config.Token, "accessTokenExpiresAt": time.Now().Add(time.Hour).UnixMilli(),
				"refreshToken": user.Refresh, "refreshTokenExpiresAt": time.Now().Add(24 * time.Hour).UnixMilli(),
			}}
		}
		json.NewEncoder(w).Encode(out)
	})
	view, err := service.CloudResolvePairing(ctx, server.URL, "Test device", server.URL+"/pair#v1."+ticket)
	if err != nil || len(view.Fingerprint) != 64 || store.data != nil {
		t.Fatal("preview", err)
	}
	code, err := service.CloudClaimPairing(ctx, view.ID, view.Fingerprint)
	if err != nil || code.Code != "00012345" || store.data != nil {
		t.Fatal("claim", err)
	}
	for _, want := range []string{"retry", "approved", "storage", "completed"} {
		store.locked = want == "storage"
		status, err := service.CloudPollPairing(ctx, view.ID)
		if err != nil || status.State != want || (want != "completed" && store.data != nil) {
			t.Fatal("unexpected progress", want, err)
		}
	}
	state, err := service.CloudState()
	if err != nil || state.User.Provider != "pairing" || state.User.DeviceID == "" || state.Connected != "" {
		t.Fatal("missing paired sign-in", err)
	}
	hosts, err := service.CloudHosts(ctx)
	if err != nil || len(hosts) != 1 || hosts[0].Trust != "pinned" {
		t.Fatal("untrusted paired host", err)
	}
	wire, _ := json.Marshal([]any{view, state, hosts})
	for _, secret := range []string{ticket, code.Code, server.Config.Token, user.Refresh, server.HostIdentityKey} {
		if bytes.Contains(wire, []byte(secret)) {
			t.Fatal("pairing material leaked to a WebView response")
		}
	}
	conn, err := service.ConnectCloud(ctx, server.HostID, hosts[0].Fingerprint)
	if err != nil || !conn.DSH {
		t.Fatal("paired login could not connect to DSH", err)
	}
}
