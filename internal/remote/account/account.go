package account

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Swkings/dsh-Go/internal/vault"
	"github.com/Swkings/dsh-Go/internal/version"
)

type Account struct {
	Store     vault.Store
	transport http.RoundTripper
	qr        *challenge
	pair      *pairing
}

// Only local transactions hold this lock. Two windows can share a vault,
// and a stale network response must never replace a newer sign-in.
var records sync.Mutex

type State struct {
	Server     string `json:"server"`
	Account    string `json:"account"`
	DeviceID   string `json:"deviceId"`
	DeviceName string `json:"deviceName"`
	Provider   string `json:"provider"`
}

type tokens struct {
	Access         string `json:"accessToken"`
	AccessExpires  int64  `json:"accessTokenExpiresAt"`
	Refresh        string `json:"refreshToken"`
	RefreshExpires int64  `json:"refreshTokenExpiresAt"`
}

func validToken(s string) bool {
	return len(s) >= 16 && len(s) <= 8192 && !strings.ContainsAny(s, "\r\n")
}
func (t *tokens) UnmarshalJSON(raw []byte) error {
	type payload tokens
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode((*payload)(t)) != nil || !validToken(t.Access) || !validToken(t.Refresh) ||
		t.AccessExpires <= 0 || t.RefreshExpires <= 0 || t.AccessExpires > 1<<53-1 || t.RefreshExpires > 1<<53-1 {
		return errInvalid
	}
	return nil
}

type login struct {
	State
	Tokens  tokens
	Private []byte
}

type identity struct {
	Server   string
	DeviceID string
	Private  []byte
}
type record struct {
	Previous *identity
	Current  *login
	Pins     map[string]map[string]string
}

func (a *Account) vault() vault.Store {
	if a.Store != nil {
		return a.Store
	}
	return vault.Record("remote-account-v1")
}

func (a *Account) read() (record, error) {
	var r record
	b, err := a.vault().Read()
	if err != nil {
		return r, err
	}
	if b != nil && json.Unmarshal(b, &r) != nil {
		return record{}, vault.ErrInvalid
	}
	if s := r.Current; s != nil {
		server, err := origin(s.Server)
		if err != nil || server != s.Server || s.Account == "" || s.DeviceID == "" || s.Tokens.Access == "" || len(s.Private) != 32 {
			return record{}, vault.ErrInvalid
		}
	}
	if r.Pins == nil {
		r.Pins = make(map[string]map[string]string)
	}
	return r, nil
}
func (a *Account) write(r record) error {
	b, err := json.Marshal(r)
	if err != nil {
		return vault.ErrInvalid
	}
	return a.vault().Write(b)
}
func (a *Account) current() (*login, error) {
	records.Lock()
	defer records.Unlock()
	r, err := a.read()
	return r.Current, err
}

func (a *Account) Status() (State, error) {
	records.Lock()
	defer records.Unlock()
	r, err := a.read()
	if err != nil {
		return State{}, err
	}
	if r.Current != nil {
		return r.Current.State, nil
	}
	if r.Previous != nil {
		return State{Server: r.Previous.Server}, nil
	}
	return State{Server: DefaultServer}, nil
}

func newDevice() (string, *ecdh.PrivateKey, error) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", nil, err
	}
	var id [16]byte
	rand.Read(id[:])
	ms := time.Now().UnixMilli()
	for i := 5; i >= 0; i-- {
		id[i] = byte(ms)
		ms >>= 8
	}
	id[6] = id[6]&15 | 0x70
	id[8] = id[8]&63 | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:]), key, nil
}

func (a *Account) Login(ctx context.Context, server, name, email, password string) error {
	host, err := origin(server)
	if err != nil {
		return err
	}
	if strings.TrimSpace(email) == "" || password == "" {
		return errors.New("INVALID_CREDENTIALS")
	}
	if err = a.canLogin(name); err != nil {
		return err
	}
	var reply struct{ Token, Account string }
	if err = a.request(ctx, host, "POST", "/api/v1/auth/login", "", map[string]string{"email": strings.TrimSpace(email), "password": password}, &reply); err != nil {
		return err
	}
	return a.register(ctx, host, name, reply.Account, reply.Token, "password")
}

func (a *Account) canLogin(name string) error {
	if strings.TrimSpace(name) == "" || len(name) > 128 {
		return errors.New("INVALID_DEVICE_NAME")
	}
	old, err := a.current()
	if err != nil {
		return err
	}
	if old != nil {
		return errors.New("ALREADY_SIGNED_IN")
	}
	return nil
}

func (a *Account) register(ctx context.Context, server, name, user, token, provider string) error {
	if !validToken(token) || strings.TrimSpace(user) == "" {
		return errInvalid
	}
	records.Lock()
	known, err := a.read()
	records.Unlock()
	if err != nil {
		return err
	}
	if known.Current != nil {
		return errors.New("ALREADY_SIGNED_IN")
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		var id string
		var key *ecdh.PrivateKey
		if known.Previous != nil && known.Previous.Server == server && attempt == 0 {
			id = known.Previous.DeviceID
			key, err = ecdh.X25519().NewPrivateKey(known.Previous.Private)
		} else {
			id, key, err = newDevice()
		}
		if err != nil {
			return err
		}
		device := map[string]string{"deviceId": id, "identityKey": base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), "platform": runtime.GOOS, "role": "client", "clientVersion": version.Version, "name": name}
		var pair tokens
		err = a.request(ctx, server, "POST", "/api/v1/devices/register", token, map[string]any{"v": 1, "device": device}, &pair)
		if err != nil {
			if f, ok := err.(*failure); ok && !f.retryable && attempt == 0 && (f.code == "DEVICE_REVOKED" || f.code == "PEER_IDENTITY_MISMATCH") {
				continue
			}
			return err
		}

		records.Lock()
		defer records.Unlock()
		r, err := a.read()
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if r.Current != nil {
			return errors.New("ALREADY_SIGNED_IN")
		}
		r.Previous = nil
		r.Current = &login{State{server, user, id, name, provider}, pair, key.Bytes()}
		a.qr = nil
		a.clearPairing()
		return a.write(r)
	}
	return errInvalid
}
