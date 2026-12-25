package account

import (
	"context"
	"crypto/ecdh"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/Swkings/dsh-Go/internal/remote/wire"
	"github.com/flynn/noise"
)

type Host struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Platform    string `json:"platform"`
	Online      bool   `json:"online"`
	LastSeenAt  int64  `json:"lastSeenAt"`
	Version     string `json:"version"`
	Trust       string `json:"trust"`
	Fingerprint string `json:"fingerprint"`
	Pinned      string `json:"pinned"`
}

type descriptor struct {
	DeviceID, Name, Platform, Role, MembershipID, IdentityKey string
	Online                                                    *bool
	LastSeenAt                                                int64
	HarnessVersion                                            string
}

func validID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, "/\\")
}

func fingerprint(value string) string {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil || len(raw) != 32 || len(value) != 43 {
		return ""
	}
	digest := sha256.Sum256(raw)
	return fmt.Sprintf("%X", digest[:6])
}

func (a *Account) peer(ctx context.Context, s *login, id string) (descriptor, error) {
	var d descriptor
	if !validID(id) {
		return d, errInvalid
	}
	path := "/api/v1/devices/" + url.PathEscape(id)
	if _, err := a.authorized(ctx, s, "", "GET", path, &d); err != nil {
		return d, err
	}
	if d.DeviceID != id || d.Role != "host" || d.Name == "" || d.MembershipID == "" || d.IdentityKey == "" {
		return d, errInvalid
	}
	if d.Online == nil {
		var presence struct {
			DeviceID   string
			Online     *bool
			LastSeenAt int64
		}
		if _, err := a.authorized(ctx, s, "", "GET", path+"/presence", &presence); err != nil {
			return d, err
		}
		if presence.Online == nil || presence.DeviceID != "" && presence.DeviceID != id {
			return d, errInvalid
		}
		d.Online, d.LastSeenAt = presence.Online, presence.LastSeenAt
	}
	return d, nil
}

func (a *Account) Hosts(ctx context.Context) ([]Host, error) {
	var list struct{ Items []descriptor }
	s, err := a.authorized(ctx, nil, "", "GET", "/api/v1/devices", &list)
	if err != nil {
		return nil, err
	}
	if list.Items == nil {
		return nil, errInvalid
	}
	var peers []descriptor
	for _, item := range list.Items {
		if item.Role != "host" || item.MembershipID == "" || item.DeviceID == "" {
			continue
		}
		peer, err := a.peer(ctx, s, item.DeviceID)
		if err != nil {
			return nil, err
		}
		if peer.LastSeenAt == 0 {
			peer.LastSeenAt = item.LastSeenAt
		}
		if peer.HarnessVersion == "" {
			peer.HarnessVersion = item.HarnessVersion
		}
		peers = append(peers, peer)
	}
	records.Lock()
	defer records.Unlock()
	r, err := a.read()
	if err != nil {
		return nil, err
	}
	if r.Current == nil || r.Current.DeviceID != s.DeviceID {
		return nil, errAuth
	}
	hosts := make([]Host, 0, len(peers))
	for _, d := range peers {
		pinned := r.Pins[s.Server][d.DeviceID]
		print := fingerprint(d.IdentityKey)
		trust := "unpinned"
		switch {
		case print == "":
			trust = "unknown"
		case pinned == d.IdentityKey:
			trust = "pinned"
		case pinned != "":
			trust = "keyChanged"
		}
		hosts = append(hosts, Host{d.DeviceID, d.Name, d.Platform, *d.Online, d.LastSeenAt, d.HarnessVersion, trust, print, fingerprint(pinned)})
	}
	return hosts, nil
}

func (a *Account) pin(s *login, d descriptor, confirmed string) error {
	records.Lock()
	defer records.Unlock()
	r, err := a.read()
	if err != nil {
		return err
	}
	if r.Current == nil || r.Current.DeviceID != s.DeviceID {
		return errAuth
	}
	if r.Pins[s.Server] == nil {
		r.Pins[s.Server] = map[string]string{}
	}
	key := r.Pins[s.Server][d.DeviceID]
	if key != "" && key != d.IdentityKey {
		return errChanged
	}
	if confirmed == "" && key == "" || confirmed != "" && confirmed != fingerprint(d.IdentityKey) {
		return errors.New("HOST_NOT_TRUSTED")
	}
	if key != "" {
		return nil
	}
	r.Pins[s.Server][d.DeviceID] = d.IdentityKey
	return a.write(r)
}

func (a *Account) Forget(ctx context.Context, id, deviceID string, revoke bool) error {
	if !validID(id) {
		return errInvalid
	}
	s, err := a.current()
	if err != nil {
		return err
	}
	if s == nil || s.DeviceID != deviceID {
		return errAuth
	}
	if revoke {
		if _, err = a.authorized(ctx, s, "", "DELETE", "/api/v1/device-memberships/"+url.PathEscape(id), nil); err != nil {
			return err
		}
	}
	records.Lock()
	defer records.Unlock()
	r, err := a.read()
	if err != nil {
		return err
	}
	if r.Current == nil || r.Current.DeviceID != s.DeviceID {
		return errAuth
	}
	delete(r.Pins[s.Server], id)
	return a.write(r)
}

func (a *Account) ConnectConfig(ctx context.Context, id, confirmed string) (wire.Config, error) {
	var cfg wire.Config
	s, err := a.current()
	if err != nil {
		return cfg, err
	}
	if s == nil {
		return cfg, errAuth
	}
	peer, err := a.peer(ctx, s, id)
	if err != nil {
		return cfg, err
	}
	if !*peer.Online {
		return cfg, errors.New("HOST_OFFLINE")
	}
	if fingerprint(peer.IdentityKey) == "" {
		return cfg, errInvalid
	}
	if err = a.pin(s, peer, confirmed); err != nil {
		return cfg, err
	}
	gateway, err := a.discover(ctx, s, id)
	if err != nil {
		return cfg, err
	}
	s, err = a.same(s)
	if err != nil {
		return cfg, err
	}
	key, err := ecdh.X25519().NewPrivateKey(s.Private)
	if err != nil {
		return cfg, errInvalid
	}
	hostKey, _ := base64.RawURLEncoding.DecodeString(peer.IdentityKey)
	return wire.Config{
		Server: s.Server, Gateway: gateway, Token: s.Tokens.Access, DeviceID: s.DeviceID, HostID: id,
		HostName: peer.Name, HostKey: hostKey, Fingerprint: fingerprint(peer.IdentityKey), DeviceKey: noise.DHKey{Private: key.Bytes(), Public: key.PublicKey().Bytes()},
		ICE: func(ctx context.Context, connectionID string) ([]wire.ICEServer, error) {
			return a.ice(ctx, s, gateway, connectionID)
		},
	}, nil
}
