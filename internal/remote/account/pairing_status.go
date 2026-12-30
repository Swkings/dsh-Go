package account

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Swkings/dsh-Go/internal/vault"
)

type PairingProgress struct {
	State string `json:"state"`
	Delay int    `json:"delay"`
}

type pairCredentials struct {
	Account, AccountKind           string
	Device                         pairDevice
	InboundOnly, PairingRestricted *bool
	Tokens                         tokens
}

type pairStatus struct {
	V                               int
	SessionID, State, FailureReason string
	Host, Mobile                    pairDevice
	RecoverUntil                    int64
	Credentials                     pairCredentials
}

// One poll per call lets a backgrounded document pause without consuming
// the session. Only the still-current attempt can commit an approved receipt.
func (a *Account) PollPairing(ctx context.Context, id string) (PairingProgress, error) {
	records.Lock()
	p := a.pair
	if p == nil || p.preview.ID != id || !p.claimed || p.cancel != nil {
		records.Unlock()
		return PairingProgress{}, errPairCancelled
	}
	if time.Now().After(p.until) {
		a.clearPairing()
		records.Unlock()
		return PairingProgress{}, errPairExpired
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	p.cancel = cancel
	records.Unlock()
	path := p.path("mobile/status")
	body := []byte("{}")
	var status pairStatus
	err := a.requestBytes(ctx, p.preview.Server, "POST", path, "", pairingProof(p.proof, path, body), body, &status)
	records.Lock()
	defer records.Unlock()
	if a.pair != p || ctx.Err() != nil {
		if a.pair == p {
			a.clearPairing()
		}
		return PairingProgress{}, errPairCancelled
	}
	p.cancel = nil
	if f, ok := err.(*failure); ok {
		if f.code == "PAIRING_NOT_FOUND" {
			err = errPairExpired
		} else if f.retryable {
			p.delay = min(max(5000, p.delay*2), 15000)
			return PairingProgress{"retry", p.delay}, nil
		}
	}
	if err == nil {
		err = a.acceptStatus(p, status)
	}
	if errors.Is(err, vault.ErrUnavailable) && time.Now().Add(2500*time.Millisecond).Before(p.until) {
		return PairingProgress{"storage", 2500}, nil
	}
	if err != nil {
		a.clearPairing()
		return PairingProgress{}, err
	}
	if status.State == "completed" {
		a.clearPairing()
		return PairingProgress{State: status.State}, nil
	}
	p.delay = 2500
	return PairingProgress{status.State, p.delay}, nil
}

func (a *Account) acceptStatus(p *pairing, status pairStatus) error {
	if status.V != 1 || status.SessionID != p.offer.SessionID || !status.Host.matches(p.offer.Host) || !status.Mobile.matches(p.mobile) {
		return errIdentity
	}
	if status.RecoverUntil > 0 && status.RecoverUntil <= 8640000000000000 {
		p.until = time.UnixMilli(status.RecoverUntil).Add(2 * time.Minute)
	}
	switch status.State {
	case "created", "claimed", "approved":
		return nil
	case "cancelled":
		return errPairCancelled
	case "expired":
		return errPairExpired
	case "failed":
		switch status.FailureReason {
		case "", "verification_failed":
			return errors.New("PAIRING_CODE_REJECTED")
		case "PAIRING_ACCOUNT_CONFLICT":
			return errConflict
		default:
			return errors.New("PAIRING_FAILED")
		}
	case "completed":
		return a.commitPairing(p, status.Credentials)
	default:
		return errInvalid
	}
}

func (a *Account) commitPairing(p *pairing, c pairCredentials) error {
	now := time.Now().UnixMilli()
	if strings.TrimSpace(c.Account) == "" || len([]rune(c.Account)) > 320 ||
		c.AccountKind != "device_only" && c.AccountKind != "standard" || !c.Device.matches(p.mobile) ||
		c.InboundOnly == nil || *c.InboundOnly || c.PairingRestricted == nil ||
		c.Tokens.AccessExpires <= now || c.Tokens.RefreshExpires <= now {
		return errIdentity
	}
	server, host := p.preview.Server, p.offer.Host
	r, err := a.pairingRecord(server, host)
	if err != nil {
		return err
	}
	r.Previous = nil
	r.Current = &login{State{server, c.Account, p.mobile.DeviceID, p.mobile.Name, "pairing"}, c.Tokens, p.private}
	if r.Pins[server] == nil {
		r.Pins[server] = map[string]string{}
	}
	r.Pins[server][host.DeviceID] = host.IdentityKey
	// The client and its approved Host pin are one vault transaction.
	if err = a.write(r); err == nil {
		a.qr = nil
	}
	return err
}
