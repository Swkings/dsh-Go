package account

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/vault"
)

func TestPairingProofMatchesDart(t *testing.T) {
	raw, err := os.ReadFile("../../../packages/dsh_remote/test/fixtures/pairing/proof_v1.json")
	var vector struct {
		SessionID, DevicePrivateKey, ServerPublicKey string
		Vectors                                      []struct{ Side, Path, Body, ProofKey, Proof string }
	}
	if err != nil || json.Unmarshal(raw, &vector) != nil {
		t.Fatal("missing pairing vector")
	}
	key, err := ecdh.X25519().NewPrivateKey(keyBytes(vector.DevicePrivateKey))
	if err != nil {
		t.Fatal(err)
	}
	proof, err := proofKey(key, vector.ServerPublicKey, vector.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, v := range vector.Vectors {
		if v.Side != "mobile" {
			continue
		}
		found = true
		if !bytes.Equal(proof, keyBytes(v.ProofKey)) || pairingProof(proof, v.Path, []byte(v.Body)) != v.Proof {
			t.Fatal("pairing proof differs from Dart")
		}
	}
	if !found {
		t.Fatal("missing mobile vector")
	}
}

func pairTestOffer() pairOffer {
	enc := func() string {
		var key [32]byte
		rand.Read(key[:])
		return base64.RawURLEncoding.EncodeToString(key[:])
	}
	return pairOffer{1, "12345678-abcd-0000-0000-abcdef123456", enc(), enc(), time.Now().Add(3 * time.Minute).UnixMilli(), pairDevice{"host", "Desk", "host", "linux", enc()}}
}

func legacyPairScan(origin string, o pairOffer) string {
	b, _ := json.Marshal(map[string]any{
		"type": "dsh.remote.pairing", "serverUrl": origin, "v": o.V, "sessionId": o.SessionID, "host": o.Host,
		"expiresAt": o.ExpiresAt, "scanSecret": o.ScanSecret, "serverPublicKey": o.ServerPublicKey,
	})
	return string(b)
}

func TestLegacyPairingDescriptor(t *testing.T) {
	const server = "https://server.test"
	offer := pairTestOffer()
	raw := legacyPairScan(server, offer)
	got, _, err := parsePairing(server, raw)
	if err != nil || got != offer {
		t.Fatal("invalid legacy pairing projection", err)
	}
	for _, key := range []string{"name", "platform"} {
		missing := strings.Replace(raw, `"`+key+`":`, `"other":`, 1)
		if _, _, err := parsePairing(server, missing); !errors.Is(err, errScan) {
			t.Fatal("missing field accepted", key)
		}
	}
}

func TestPairingScanAndCapabilities(t *testing.T) {
	ctx := t.Context()
	var requests atomic.Int32
	var supported atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != "GET" || r.URL.String() != "/api/v1/auth/oauth/providers" {
			t.Error("unexpected pairing request")
		}
		if !supported.Load() {
			w.WriteHeader(404)
			return
		}
		reply(w, map[string]any{"items": []any{}, "capabilities": map[string]any{"devicePairing": "dsh-pairing-v1"}})
	}))
	defer server.Close()
	a := &Account{Store: new(memory)}
	o := pairTestOffer()
	bad := o
	bad.Host.Role = "client"
	link := "/pair#v1." + o.ScanSecret
	for _, text := range []string{"dshgo://pair?v=1", "https://other.test" + link, server.URL + "/unrelated" + link,
		server.URL + "/pair?q=1#v1." + o.ScanSecret, server.URL + link + "x", "https://name@server.test" + link,
		strings.Repeat("a", 4097), legacyPairScan(server.URL, bad), legacyPairScan("https://other.test", o)} {
		if _, err := a.ResolvePairing(ctx, server.URL, "Client", text); err == nil {
			t.Fatal("invalid scan accepted")
		}
	}
	if requests.Load() != 0 {
		t.Fatal("invalid scan reached the server")
	}
	old := legacyPairScan(server.URL, o)
	if _, err := a.ResolvePairing(ctx, server.URL, "Client", old); !errors.Is(err, errNoPair) {
		t.Fatal("unexpected discovery result", err)
	}
	supported.Store(true)
	if _, err := a.ResolvePairing(ctx, server.URL, "Client", server.URL+link); !errors.Is(err, errNoPair) {
		t.Fatal("missing short code capability accepted")
	}
	view, err := a.ResolvePairing(ctx, server.URL, "Client", old)
	if err != nil || view.Name != "Desk" || requests.Load() != 3 {
		t.Fatal("legacy QR did not resolve locally", err)
	}
	if _, err = a.ClaimPairing(ctx, view.ID, view.Fingerprint[:12]); err == nil || err.Error() != "HOST_NOT_TRUSTED" {
		t.Fatal("short fingerprint accepted")
	}
	if err = a.CancelPairing(view.ID); err != nil || requests.Load() != 3 {
		t.Fatal("cancelling preview sent a claim")
	}
	if _, err = a.ClaimPairing(ctx, view.ID, view.Fingerprint); !errors.Is(err, errPairCancelled) {
		t.Fatal("retired preview accepted")
	}
	o.ExpiresAt = time.Now().Add(-3 * time.Minute).UnixMilli()
	if _, _, err = parsePairing(server.URL, legacyPairScan(server.URL, o)); !errors.Is(err, errPairExpired) {
		t.Fatal("expired QR accepted")
	}
}

func pairTestStatus() (*pairing, pairStatus) {
	o := pairTestOffer()
	id, key, _ := newDevice()
	device := pairDevice{id, "Test", "client", "linux", base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())}
	p := &pairing{preview: PairingPreview{ID: rand.Text(), Server: "https://server.test"}, offer: o, mobile: device, private: key.Bytes(), claimed: true, until: time.Now().Add(time.Minute)}
	c := pairCredentials{"user", "device_only", device, new(false), new(true), issue()}
	return p, pairStatus{V: 1, SessionID: o.SessionID, State: "completed", Host: o.Host, Mobile: device, Credentials: c}
}

func TestPairingRejectsUnboundReceipts(t *testing.T) {
	for label, change := range map[string]func(*pairStatus){
		"wrong session":        func(s *pairStatus) { s.SessionID = "different" },
		"wrong host":           func(s *pairStatus) { s.Host.IdentityKey = s.Mobile.IdentityKey },
		"wrong client":         func(s *pairStatus) { s.Mobile.DeviceID = "other" },
		"wrong role":           func(s *pairStatus) { s.Credentials.Device.Role = "host" },
		"swapped credential":   func(s *pairStatus) { s.Credentials.Device.IdentityKey = s.Host.IdentityKey },
		"missing restriction":  func(s *pairStatus) { s.Credentials.PairingRestricted = nil },
		"missing inbound flag": func(s *pairStatus) { s.Credentials.InboundOnly = nil },
		"host credentials":     func(s *pairStatus) { s.Credentials.InboundOnly = new(true) },
		"account type":         func(s *pairStatus) { s.Credentials.AccountKind = "other" },
		"expired token":        func(s *pairStatus) { s.Credentials.Tokens.RefreshExpires = time.Now().UnixMilli() - 1 },
		"failed":               func(s *pairStatus) { s.State = "failed"; s.FailureReason = "verification_failed" },
		"cancelled":            func(s *pairStatus) { s.State = "cancelled" },
		"expired":              func(s *pairStatus) { s.State = "expired" },
	} {
		t.Run(label, func(t *testing.T) {
			p, s := pairTestStatus()
			store := new(memory)
			a := &Account{Store: store, pair: p}
			change(&s)
			if err := a.acceptStatus(p, s); err == nil || store.data != nil {
				t.Fatal("invalid pairing committed")
			}
		})
	}
}

type pairStore struct {
	memory
	reject bool
}

func (s *pairStore) Write(b []byte) error {
	if s.reject {
		return vault.ErrUnavailable
	}
	return s.memory.Write(b)
}

func TestPairingProtectsNewerAccountAndPin(t *testing.T) {
	p, status := pairTestStatus()
	a, owner := signedAccount(t, p.preview.Server)
	if err := a.acceptStatus(p, status); !errors.Is(err, errConflict) {
		t.Fatal("another login was replaced")
	}
	if current, _ := a.current(); current == nil || current.DeviceID != owner.DeviceID {
		t.Fatal("active account changed")
	}
	store := &pairStore{}
	a = &Account{Store: store, pair: p}
	if err := a.write(record{Pins: map[string]map[string]string{p.preview.Server: {p.offer.Host.DeviceID: p.mobile.IdentityKey}}}); err != nil {
		t.Fatal(err)
	}
	if err := a.acceptStatus(p, status); !errors.Is(err, errChanged) {
		t.Fatal("earlier pin was overwritten")
	}
	store.data = nil
	store.reject = true
	if err := a.acceptStatus(p, status); !errors.Is(err, vault.ErrUnavailable) || store.data != nil {
		t.Fatal("partial commit")
	}
	store.reject = false
	if err := a.acceptStatus(p, status); err != nil {
		t.Fatal(err)
	}
	r, err := a.read()
	if err != nil || r.Current == nil || r.Current.DeviceID != p.mobile.DeviceID || r.Pins[p.preview.Server][status.Host.DeviceID] != status.Host.IdentityKey {
		t.Fatal("missing verified host pin or login")
	}
}

type latePairing func(*http.Request) (*http.Response, error)

func (rt latePairing) RoundTrip(r *http.Request) (*http.Response, error) { return rt(r) }

// A transport may already have received an approval when the document goes
// away. A stale callback must not publish it, or cancel the next attempt.
func TestPairingCancelRetiresInflightApproval(t *testing.T) {
	p, status := pairTestStatus()
	p.proof = make([]byte, 32)
	store := new(memory)
	arrived, release := make(chan struct{}), make(chan struct{})
	ctx := t.Context()
	var cancelled atomic.Bool
	a := &Account{Store: store, pair: p, transport: latePairing(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		if string(raw) != "{}" || r.Header.Get("X-DSH-Pairing-Proof") != pairingProof(p.proof, r.URL.Path, raw) {
			t.Error("missing pairing proof")
		}
		switch r.URL.Path {
		case p.path("mobile/status"):
			close(arrived)
			<-release
		case p.path("mobile/cancel"):
			cancelled.Store(true)
		default:
			t.Error("unknown action")
		}
		data, _ := json.Marshal(status)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
	})}
	result := make(chan error, 1)
	go func() { _, err := a.PollPairing(ctx, p.preview.ID); result <- err }()
	<-arrived
	if err := a.CancelPairing(p.preview.ID); err != nil || !cancelled.Load() {
		t.Error("missing cancellation", err)
	}
	next, _ := pairTestStatus()
	records.Lock()
	a.pair = next
	records.Unlock()
	close(release)
	if err := <-result; !errors.Is(err, errPairCancelled) || store.data != nil {
		t.Fatal("late pairing receipt reached storage")
	}
	if err := a.CancelPairing(p.preview.ID); err != nil || a.pair != next {
		t.Fatal("old cancel affected new attempt")
	}
}
