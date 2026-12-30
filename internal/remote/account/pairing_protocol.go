package account

import (
	"context"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	errScan          = errors.New("PAIRING_SCAN_INVALID")
	errNoPair        = errors.New("PAIRING_UNSUPPORTED")
	errPairExpired   = errors.New("PAIRING_EXPIRED")
	errPairCancelled = errors.New("PAIRING_CANCELLED")
	errIdentity      = errors.New("PAIRING_IDENTITY_MISMATCH")
	errConflict      = errors.New("PAIRING_ACCOUNT_CONFLICT")
	pairSessionID    = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	pairCode         = regexp.MustCompile(`^[0-9]{8}$`)
)

type pairDevice struct {
	DeviceID    string `json:"deviceId"`
	Name        string `json:"name"`
	Role        string `json:"role"`
	Platform    string `json:"platform"`
	IdentityKey string `json:"identityKey"`
}

func (d *pairDevice) UnmarshalJSON(raw []byte) error {
	var data struct {
		DeviceID, Role, IdentityKey string
		Name, Platform              *string
	}
	if json.Unmarshal(raw, &data) != nil || data.Name == nil || data.Platform == nil {
		return errInvalid
	}
	*d = pairDevice{data.DeviceID, *data.Name, data.Role, *data.Platform, data.IdentityKey}
	return nil
}

func (d pairDevice) valid() bool {
	return validID(d.DeviceID) && len(d.DeviceID) <= 128 && len([]rune(d.Name)) <= 256 &&
		len([]rune(d.Platform)) <= 64 && keyBytes(d.IdentityKey) != nil
}

func (d pairDevice) matches(other pairDevice) bool {
	return d.valid() && d.Role == other.Role && d.DeviceID == other.DeviceID && d.IdentityKey == other.IdentityKey
}

type pairOffer struct {
	V                                      int
	SessionID, ServerPublicKey, ScanSecret string
	ExpiresAt                              int64
	Host                                   pairDevice
}

func keyBytes(value string) []byte {
	if len(value) != 43 {
		return nil
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil || len(b) != 32 {
		return nil
	}
	return b
}

func (o pairOffer) check(ticket string) error {
	if o.V != 1 || !pairSessionID.MatchString(o.SessionID) || keyBytes(o.ServerPublicKey) == nil ||
		keyBytes(o.ScanSecret) == nil || ticket != "" && ticket != o.ScanSecret || !o.Host.valid() ||
		o.Host.Role != "host" || o.Host.IdentityKey == o.ServerPublicKey {
		return errScan
	}
	now := time.Now()
	if o.ExpiresAt < now.Add(-2*time.Minute).UnixMilli() || o.ExpiresAt > now.Add(10*time.Minute).UnixMilli() {
		return errPairExpired
	}
	return nil
}

// QR text is data, never a navigation target. Compare the configured origin
// before sending even discovery traffic, and never attach the ticket to a URL.
func parsePairing(server, text string) (pairOffer, string, error) {
	var offer pairOffer
	if len(text) > 4096 || !utf8.ValidString(text) {
		return offer, "", errScan
	}
	text = strings.TrimSpace(text)
	var host, ticket string
	if strings.HasPrefix(text, "{") {
		var legacy struct {
			Type, ServerURL string
			pairOffer
		}
		if json.Unmarshal([]byte(text), &legacy) != nil || legacy.Type != "dsh.remote.pairing" {
			return offer, "", errScan
		}
		var err error
		host, err = origin(legacy.ServerURL)
		if err != nil || host != legacy.ServerURL {
			return offer, "", errScan
		}
		offer = legacy.pairOffer
		if err = offer.check(""); err != nil {
			return offer, "", err
		}
	} else {
		u, err := url.Parse(text)
		if err != nil || u.User != nil || u.EscapedPath() != "/pair" || u.RawQuery != "" || u.ForceQuery ||
			!strings.HasPrefix(u.EscapedFragment(), "v1.") {
			return offer, "", errScan
		}
		ticket = strings.TrimPrefix(u.EscapedFragment(), "v1.")
		host, err = origin(u.Scheme + "://" + u.Host)
		if err != nil || keyBytes(ticket) == nil {
			return offer, "", errScan
		}
	}
	if host != server {
		return offer, "", errors.New("PAIRING_SERVER_MISMATCH")
	}
	return offer, ticket, nil
}

func (a *Account) pairingOffer(ctx context.Context, server, text string) (pairOffer, error) {
	o, ticket, err := parsePairing(server, text)
	if err != nil {
		return o, err
	}
	var discovery struct {
		Items        []json.RawMessage
		Capabilities struct{ DevicePairing, DevicePairingQR string }
	}
	err = a.request(ctx, server, "GET", "/api/v1/auth/oauth/providers", "", nil, &discovery)
	if f, ok := err.(*failure); ok && f.status == 404 {
		return o, errNoPair
	}
	if err != nil {
		return o, err
	}
	if discovery.Items == nil {
		return o, errInvalid
	}
	if discovery.Capabilities.DevicePairing != "dsh-pairing-v1" {
		return o, errNoPair
	}
	if ticket == "" {
		return o, nil
	}
	if discovery.Capabilities.DevicePairingQR != "fragment-ticket-v1" {
		return o, errNoPair
	}
	raw, _ := json.Marshal(map[string]string{"ticket": ticket})
	if err = a.pairRequest(ctx, server, "/api/v1/device-pairing/resolve", "", raw, &o, time.Now().Add(30*time.Second)); err != nil {
		return o, err
	}
	return o, o.check(ticket)
}

// Keep the proof and the HTTP request bound to the exact same JSON bytes,
// including retries after the server may have accepted a claim.
func (a *Account) pairRequest(ctx context.Context, server, path, proof string, raw []byte, out any, until time.Time) error {
	for delay := time.Second; ; delay = min(delay*2, 8*time.Second) {
		err := a.requestBytes(ctx, server, "POST", path, "", proof, raw, out)
		if f, ok := err.(*failure); !ok || !f.retryable || time.Now().Add(delay).After(until) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}

func proofKey(private *ecdh.PrivateKey, serverKey, session string) ([]byte, error) {
	peer, err := ecdh.X25519().NewPublicKey(keyBytes(serverKey))
	if err != nil {
		return nil, errIdentity
	}
	shared, err := private.ECDH(peer)
	if err != nil {
		return nil, errIdentity
	}
	defer clear(shared)
	return hkdf.Key(sha256.New, shared, []byte(session), "dsh-pairing-v1/mobile", 32)
}

func pairingProof(key []byte, path string, body []byte) string {
	mac := hmac.New(sha256.New, key)
	fmt.Fprintf(mac, "POST\n%s\n%x", path, sha256.Sum256(body))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
