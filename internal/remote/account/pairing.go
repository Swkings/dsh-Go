package account

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Swkings/dsh-Go/internal/version"
)

// Only this projection crosses the WebView boundary. The QR ticket, proof
// material and new identity stay in Go until the Host approves this client.
type PairingPreview struct {
	ID          string `json:"id"`
	Server      string `json:"server"`
	Name        string `json:"name"`
	Platform    string `json:"platform"`
	Fingerprint string `json:"fingerprint"`
	ExpiresAt   int64  `json:"expiresAt"`
}

type PairingCode struct {
	Code      string `json:"code"`
	ExpiresAt int64  `json:"expiresAt"`
}

// records guards slot ownership and transitions, never network I/O.
type pairing struct {
	preview        PairingPreview
	offer          pairOffer
	deviceName     string
	mobile         pairDevice
	private, proof []byte
	claimed        bool
	cancel         context.CancelFunc
	until          time.Time
	delay          int
}

func (p *pairing) path(operation string) string {
	return "/api/v1/device-pairing/sessions/" + p.offer.SessionID + "/" + operation
}

func (a *Account) clearPairing() {
	if p := a.pair; p != nil && p.cancel != nil {
		p.cancel()
	}
	a.pair = nil
}

func (a *Account) CancelPairing(id string) error {
	records.Lock()
	p := a.pair
	if p == nil || p.preview.ID != id {
		records.Unlock()
		return nil
	}
	a.clearPairing()
	records.Unlock()
	if p.proof == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	path := p.path("mobile/cancel")
	body := []byte("{}")
	return a.requestBytes(ctx, p.preview.Server, "POST", path, "", pairingProof(p.proof, path, body), body, nil)
}

func (a *Account) Close() {
	records.Lock()
	defer records.Unlock()
	a.clearPairing()
}

// Never let a previously observed login or changed Host pin be overwritten.
func (a *Account) pairingRecord(server string, host pairDevice) (record, error) {
	r, err := a.read()
	if err != nil {
		return r, err
	}
	if r.Current != nil {
		return r, errConflict
	}
	if pin := r.Pins[server][host.DeviceID]; pin != "" && pin != host.IdentityKey {
		return r, errChanged
	}
	return r, nil
}

func (a *Account) ResolvePairing(ctx context.Context, server, name, text string) (PairingPreview, error) {
	host, err := origin(server)
	if err != nil {
		return PairingPreview{}, err
	}
	if err = a.canLogin(name); err != nil {
		return PairingPreview{}, err
	}
	records.Lock()
	if a.pair != nil && a.pair.proof != nil && time.Now().Before(a.pair.until) {
		records.Unlock()
		return PairingPreview{}, errors.New("PAIRING_BUSY")
	}
	a.clearPairing()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	p := &pairing{deviceName: name, cancel: cancel}
	a.pair = p
	records.Unlock()

	offer, err := a.pairingOffer(ctx, host, text)
	records.Lock()
	defer records.Unlock()
	if a.pair != p || ctx.Err() != nil {
		if a.pair == p {
			a.clearPairing()
		}
		return PairingPreview{}, errPairCancelled
	}
	if err == nil {
		_, err = a.pairingRecord(host, offer.Host)
	}
	if err != nil {
		a.clearPairing()
		return PairingPreview{}, err
	}
	p.offer = offer
	p.cancel = nil
	// The original client accepts two minutes of clock skew. Completion
	// receipts remain retrievable for five minutes after the QR expires.
	p.until = time.UnixMilli(offer.ExpiresAt).Add(7 * time.Minute)
	p.preview = PairingPreview{
		ID: rand.Text(), Server: host, Name: offer.Host.Name, Platform: offer.Host.Platform,
		Fingerprint: fmt.Sprintf("%x", sha256.Sum256(keyBytes(offer.Host.IdentityKey))), ExpiresAt: offer.ExpiresAt,
	}
	return p.preview, nil
}

func (a *Account) ClaimPairing(ctx context.Context, id, confirmed string) (PairingCode, error) {
	records.Lock()
	p := a.pair
	if p == nil || id == "" || p.preview.ID != id || p.proof != nil || p.cancel != nil {
		records.Unlock()
		return PairingCode{}, errPairCancelled
	}
	if p.preview.Fingerprint != confirmed {
		records.Unlock()
		return PairingCode{}, errors.New("HOST_NOT_TRUSTED")
	}
	if err := a.prepareClaim(p); err != nil {
		a.clearPairing()
		records.Unlock()
		return PairingCode{}, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	p.cancel = cancel
	records.Unlock()

	body, _ := json.Marshal(struct {
		ScanSecret string     `json:"scanSecret"`
		Device     pairDevice `json:"device"`
	}{p.offer.ScanSecret, p.mobile})
	path := p.path("claim")
	var reply struct {
		State, VerificationCode string
		ExpiresAt               int64
	}
	err := a.pairRequest(ctx, p.preview.Server, path, pairingProof(p.proof, path, body), body, &reply, time.UnixMilli(p.offer.ExpiresAt))
	records.Lock()
	defer records.Unlock()
	if a.pair != p {
		return PairingCode{}, errPairCancelled
	}
	p.cancel = nil
	if ctx.Err() != nil {
		return PairingCode{}, errPairCancelled
	}
	if err != nil {
		return PairingCode{}, err
	}
	if reply.State != "claimed" || !pairCode.MatchString(reply.VerificationCode) || reply.ExpiresAt <= 0 || reply.ExpiresAt > 8640000000000000 {
		return PairingCode{}, errInvalid
	}
	p.claimed = true
	p.offer.ScanSecret = ""
	return PairingCode{reply.VerificationCode, reply.ExpiresAt}, nil
}

func (a *Account) prepareClaim(p *pairing) error {
	if err := p.offer.check(""); err != nil {
		return err
	}
	if _, err := a.pairingRecord(p.preview.Server, p.offer.Host); err != nil {
		return err
	}
	id, key, err := newDevice()
	if err != nil {
		return err
	}
	public := base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	if id == p.offer.Host.DeviceID || public == p.offer.Host.IdentityKey {
		return errIdentity
	}
	p.mobile = pairDevice{id, p.deviceName, "client", version.Platform, public}
	p.private = key.Bytes()
	p.proof, err = proofKey(key, p.offer.ServerPublicKey, p.offer.SessionID)
	return err
}
