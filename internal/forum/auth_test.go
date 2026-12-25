package forum

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"testing"
)

type memoryStore struct {
	data              []byte
	readErr, writeErr error
}

func (s *memoryStore) Read() ([]byte, error) { return s.data, s.readErr }
func (s *memoryStore) Write(data []byte) error {
	if s.writeErr != nil {
		return s.writeErr
	}
	s.data = data
	return nil
}
func (s *memoryStore) Delete() error { s.data = nil; return nil }

func TestAuthorizeAndPaste(t *testing.T) {
	ctx := t.Context()
	store := new(memoryStore)
	a := &Account{store: store}
	begin := func() url.Values {
		t.Helper()
		raw, err := a.Begin()
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme+"://"+u.Host+u.Path != origin+"/user-api-key/new" {
			t.Fatal("incorrect origin")
		}
		q := u.Query()
		if q.Get("application_name") != "dsh-go" || q.Has("auth_redirect") || q.Get("padding") != "oaep" ||
			q.Get("scopes") != "read,write,notifications,session_info" || len(q.Get("nonce")) != 32 || len(q.Get("client_id")) != 32 {
			t.Fatal("incorrect manual authorization parameters")
		}
		return q
	}
	first := begin()
	q := begin()
	if first.Get("nonce") == q.Get("nonce") || first.Get("public_key") != q.Get("public_key") || first.Get("client_id") != q.Get("client_id") {
		t.Fatal("nonce must be fresh and installation identity stable")
	}
	block, _ := pem.Decode([]byte(q.Get("public_key")))
	if block == nil || block.Type != "PUBLIC KEY" {
		t.Fatal("expected SPKI PEM")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil || pub.(*rsa.PublicKey).N.BitLen() != 2048 {
		t.Fatal("wrong public key")
	}
	seal := func(nonce, key string) string {
		data, _ := json.Marshal(map[string]string{"key": key, "nonce": nonce})
		cipher, err := rsa.EncryptOAEP(sha1.New(), rand.Reader, pub.(*rsa.PublicKey), data, nil)
		if err != nil {
			t.Fatal("failed to prepare response")
		}
		s := base64.StdEncoding.EncodeToString(cipher)
		return " \t" + s[:60] + "\r\n" + s[60:] + "\n"
	}
	a = &Account{store: store, transport: response(200, `{"current_user":{"id":3,"username":"demo","name":"烟囱","can_create_topic":false,"all_unread_notifications_count":4,"unread_notifications":2,"unread_high_priority_notifications":1,"trust_level":2}}`).transport}
	if status, err := a.Status(ctx); err != nil || !status.Waiting || status.SignedIn {
		t.Fatal("lost pending login")
	}
	for _, raw := range []string{"bad", seal(first.Get("nonce"), "fixture"), seal(q.Get("nonce"), ""), seal(q.Get("nonce"), "\n")} {
		if err := a.Complete(raw); !errors.Is(err, errPayload) {
			t.Fatal("accepted malformed or stale response")
		}
	}
	raw := seal(q.Get("nonce"), "fixture")
	store.writeErr = errors.New("private details")
	if err := a.Complete(raw); !errors.Is(err, errStorage) {
		t.Fatal("failed vault write succeeded")
	}
	store.writeErr = nil
	if err := a.Complete(raw); err != nil {
		t.Fatal(err)
	}
	if err := a.Complete(raw); err == nil || err.Error() != "forum/no-pending" {
		t.Fatal("payload replay accepted")
	}
	if _, err := a.Begin(); err == nil || err.Error() != "forum/already-signed-in" {
		t.Fatal("unexpected new authorization")
	}
	if err := a.Like(ctx, 3, 1, true); !errors.Is(err, errSignedOut) {
		t.Fatal("unverified write allowed")
	}
	st, err := a.Status(ctx)
	if err != nil || st.Waiting || !st.SignedIn || st.Owner != 3 || st.User == nil || st.User.ID != 3 || st.User.Name != "烟囱" ||
		st.User.CanCreateTopic || st.User.Unread != 4 || st.User.TrustLevel != 2 {
		t.Fatal("current user was not verified")
	}
	web, _ := json.Marshal([]any{a, st, a.Client()})
	for _, private := range []string{"fixture", q.Get("client_id"), q.Get("nonce")} {
		if bytes.Contains(web, []byte(private)) {
			t.Fatal("credential crossed the frontend boundary")
		}
	}
	a.transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.URL.String() != origin+"/user-api-key/revoke" || r.Header.Get("User-Api-Key") != "fixture" || r.Header.Get("User-Api-Client-Id") != q.Get("client_id") {
			t.Fatal("wrong revocation request")
		}
		if bytes.Contains(store.data, []byte("fixture")) {
			t.Fatal("local credential still present during revocation")
		}
		return response(200, `{"success":"OK"}`).transport.RoundTrip(r)
	})
	if err := a.SignOut(ctx, 3); err != nil {
		t.Fatal(err)
	}
	next := begin()
	if err := a.Cancel(); err != nil {
		t.Fatal(err)
	}
	if err := a.Complete(seal(next.Get("nonce"), "fixture")); err == nil {
		t.Fatal("cancelled login accepted")
	}
	if st, err = a.Status(ctx); err != nil || st.Waiting || st.SignedIn || st.User != nil {
		t.Fatal("cancel failed")
	}
}

// Same OpenSSL vectors used by the original Flutter authentication tests.
func TestFlutterForumVectors(t *testing.T) {
	read := func(name string) []byte {
		data, err := os.ReadFile("../../app/test/forum/fixtures/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var fields map[string]string
	if json.Unmarshal(read("rsa_key.json"), &fields) != nil {
		t.Fatal("bad fixture")
	}
	num := func(field string) *big.Int {
		v, ok := new(big.Int).SetString(fields[field], 16)
		if !ok {
			t.Fatal("bad key fixture")
		}
		return v
	}
	key := &rsa.PrivateKey{PublicKey: rsa.PublicKey{N: num("n"), E: int(num("e").Int64())}, D: num("d"), Primes: []*big.Int{num("p"), num("q")}}
	r := record{Origin: origin, Private: x509.MarshalPKCS1PrivateKey(key), ClientID: "fixture", Pending: "c0ffee00c0ffee00c0ffee00c0ffee00"}
	var value string
	for _, mode := range []string{"oaep", "pkcs1"} {
		a := &Account{store: new(memoryStore)}
		if err := a.saveLocked(r); err != nil {
			t.Fatal(err)
		}
		if err := a.Complete(string(read("rsa_" + mode + ".b64"))); err != nil {
			t.Fatal(mode, err)
		}
		got, err := a.snapshot()
		if err != nil || got.Pending != "" || got.Key == "" || (value != "" && value != got.Key) {
			t.Fatal("inconsistent response")
		}
		value = got.Key
	}
}

func accountWith(t *testing.T, transport http.RoundTripper) *Account {
	t.Helper()
	a := &Account{store: new(memoryStore), transport: transport, verified: 3}
	if err := a.saveLocked(record{Origin: origin, Owner: 3, Key: "fixture", ClientID: "install", Private: []byte("unused")}); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestRefreshAndOfflineSignOut(t *testing.T) {
	for _, c := range []Client{response(401, ""), response(403, ""), response(404, ""), response(200, `{"current_user":null}`)} {
		a := accountWith(t, c.transport)
		if _, err := a.Status(t.Context()); !errors.Is(err, errExpired) {
			t.Fatal("expired account accepted")
		}
		if st, err := a.Status(t.Context()); err != nil || st.SignedIn || st.User != nil || st.Problem != "" {
			t.Fatal("revoked session retained")
		}
	}
	for _, owner := range []int{3, 0} {
		a := accountWith(t, transportFunc(func(r *http.Request) (*http.Response, error) {
			return nil, errors.New("private network detail")
		}))
		r, _ := a.snapshot()
		r.Owner = owner
		if err := a.saveLocked(r); err != nil {
			t.Fatal(err)
		}
		st, err := a.Status(t.Context())
		if err != nil || st.Problem != "forum/unavailable" || st.Owner != owner || st.SignedIn || st.User != nil {
			t.Fatal("offline session lost or verified")
		}
		if a.Client().key != "" {
			t.Fatal("could not browse anonymously")
		}
		if _, err = a.Notifications(t.Context(), 0); !errors.Is(err, errSignedOut) {
			t.Fatal("read private notifications without verification")
		}
		if err = a.SignOut(t.Context(), owner); err == nil || err.Error() != "forum/revoke" {
			t.Fatal("revocation failure hidden")
		}
		if st, err = a.Status(t.Context()); err != nil || st.SignedIn || st.Problem != "" {
			t.Fatal("offline local sign-out failed")
		}
	}
}

func TestLockedOrWrongOrigin(t *testing.T) {
	for _, s := range []*memoryStore{{readErr: errors.New("private")}, {data: []byte(`{"origin":"https://other.invalid","key":"fixture","client":"id","rsa":"MQ=="}`)}} {
		a := &Account{store: s, verified: 3, transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("User-Api-Key") != "" || r.Header.Get("User-Api-Client-Id") != "" {
				t.Fatal("unexpected credentials")
			}
			return response(200, `{"categories":[]}`).transport.RoundTrip(r)
		})}
		if _, err := a.Status(t.Context()); !errors.Is(err, errStorage) {
			t.Fatal("unexpected status")
		}
		if _, err := a.Client().Categories(t.Context()); err != nil {
			t.Fatal("anonymous reading blocked")
		}
		if raw, err := a.Begin(); !errors.Is(err, errStorage) || raw != "" {
			t.Fatal("wrong origin accepted")
		}
	}
}

func TestObsoleteRefreshDoesNotSignOutNewAccount(t *testing.T) {
	a := accountWith(t, nil)
	a.transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		next, _ := a.snapshot()
		next.Key, next.Owner = "new", 4
		if err := a.saveLocked(next); err != nil {
			t.Fatal(err)
		}
		a.verified = 4
		return response(403, "").transport.RoundTrip(r)
	})
	if _, err := a.Status(t.Context()); !errors.Is(err, errChanged) {
		t.Fatal("wrong status for superseded request")
	}
	if r, _ := a.snapshot(); r.Owner != 4 || r.Key != "new" {
		t.Fatal("replacement session lost")
	}
}
