package forum

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/Swkings/dsh-Go/internal/vault"
)

var (
	errStorage   = errors.New("forum/storage")
	errSignedOut = errors.New("forum/signed-out")
	errChanged   = errors.New("forum/account-changed")
	errPayload   = errors.New("forum/bad-payload")
)

// Account keeps the current session and pending sign-in in one vault record.
// The mutex protects vault transactions, never HTTP calls.
type Account struct {
	mu        sync.Mutex
	store     vault.Store
	transport http.RoundTripper
	verified  int
}

type record struct {
	Origin   string `json:"origin"`
	ClientID string `json:"client"`
	Private  []byte `json:"rsa"`
	Pending  string `json:"pending,omitempty"`
	Key      string `json:"key,omitempty"`
	Owner    int    `json:"owner,omitempty"`
}

func (a *Account) readLocked() (record, error) {
	if a.store == nil {
		a.store = vault.Record("forum-chimneys-ai")
	}
	data, err := a.store.Read()
	if err != nil {
		return record{}, errStorage
	}
	if data == nil {
		return record{Origin: origin}, nil
	}
	var r record
	if json.Unmarshal(data, &r) != nil || r.Origin != origin || r.ClientID == "" || len(r.Private) == 0 {
		return record{}, errStorage
	}
	return r, nil
}

func (a *Account) saveLocked(r record) error {
	data, err := json.Marshal(r)
	if err != nil || a.store.Write(data) != nil {
		return errStorage
	}
	return nil
}

func (a *Account) snapshot() (record, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.readLocked()
}

func (a *Account) client(r record) Client {
	return Client{transport: a.transport, key: r.Key, clientID: r.ClientID}
}

// Client allows anonymous reading when the keychain is locked.
func (a *Account) Client() Client {
	c, err := a.session(0)
	if err != nil {
		return Client{transport: a.transport}
	}
	return c
}

func randomID() string {
	var value [16]byte
	rand.Read(value[:])
	return hex.EncodeToString(value[:])
}

func (r *record) privateKey() (*rsa.PrivateKey, error) {
	key, err := x509.ParsePKCS1PrivateKey(r.Private)
	if err != nil || key.N.BitLen() < 2048 {
		return nil, errStorage
	}
	return key, nil
}

// Begin returns a URL for the native browser only. Omitting auth_redirect
// asks Discourse to show its encrypted response for a user-initiated paste.
func (a *Account) Begin() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r, err := a.readLocked()
	if err != nil {
		return "", err
	}
	if r.Key != "" {
		return "", errors.New("forum/already-signed-in")
	}
	var key *rsa.PrivateKey
	if len(r.Private) == 0 {
		key, err = rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return "", errUnavailable
		}
		r.Private = x509.MarshalPKCS1PrivateKey(key)
		r.ClientID = randomID()
	} else {
		key, err = r.privateKey()
		if err != nil {
			return "", err
		}
	}
	pub, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return "", errStorage
	}
	r.Pending = randomID()
	if err = a.saveLocked(r); err != nil {
		return "", err
	}
	query := url.Values{
		"application_name": {"dsh-go"},
		"client_id":        {r.ClientID},
		"scopes":           {"read,write,notifications,session_info"},
		"public_key":       {string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pub}))},
		"nonce":            {r.Pending},
		"padding":          {"oaep"},
	}
	return origin + "/user-api-key/new?" + query.Encode(), nil
}

func (a *Account) Cancel() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	r, err := a.readLocked()
	if err != nil || r.Pending == "" {
		return err
	}
	r.Pending = ""
	return a.saveLocked(r)
}

func (a *Account) Complete(raw string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	r, err := a.readLocked()
	if err != nil {
		return err
	}
	if r.Pending == "" {
		return errors.New("forum/no-pending")
	}
	key, err := r.privateKey()
	if err != nil {
		return err
	}
	encoded := strings.Join(strings.Fields(raw), "")
	if len(encoded) != base64.StdEncoding.EncodedLen(key.Size()) {
		return errPayload
	}
	cipher, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(cipher) != key.Size() {
		return errPayload
	}
	// Discourse uses OpenSSL's OAEP default. Older releases ignore padding.
	clear, err := rsa.DecryptOAEP(sha1.New(), rand.Reader, key, cipher, nil)
	if err != nil {
		clear, err = rsa.DecryptPKCS1v15(rand.Reader, key, cipher)
	}
	var payload struct {
		Key   string `json:"key"`
		Nonce string `json:"nonce"`
	}
	if err != nil || json.Unmarshal(clear, &payload) != nil || payload.Nonce != r.Pending ||
		strings.TrimSpace(payload.Key) == "" || strings.ContainsAny(payload.Key, "\r\n") {
		return errPayload
	}
	r.Pending, r.Key, r.Owner = "", payload.Key, 0
	a.verified = 0
	return a.saveLocked(r)
}
