package account

import (
	"context"
	"errors"
	"time"
)

type rotation struct {
	done chan struct{}
	err  error
}

// Refresh tokens are single-use. All clients sharing this device must join
// the same request; they may not resend an old token after another rotation.
var flights = map[string]*rotation{}

func (a *Account) Refresh(ctx context.Context, deviceID, access string) error {
	s, err := a.current()
	if err != nil {
		return err
	}
	if s == nil || deviceID != "" && deviceID != s.DeviceID {
		return errAuth
	}
	if access != "" && access != s.Tokens.Access {
		return nil
	}
	return a.rotate(ctx, s)
}

func (a *Account) rotate(ctx context.Context, owner *login) error {
	records.Lock()
	r, err := a.read()
	if err != nil {
		records.Unlock()
		return err
	}
	if r.Current == nil || r.Current.DeviceID != owner.DeviceID {
		records.Unlock()
		return errAuth
	}
	if r.Current.Tokens.Refresh != owner.Tokens.Refresh {
		records.Unlock()
		return nil
	}
	if err := ctx.Err(); err != nil {
		records.Unlock()
		return err
	}
	f := flights[owner.DeviceID]
	if f == nil {
		f = &rotation{done: make(chan struct{})}
		flights[owner.DeviceID] = f
		// The server may consume a token before we see the response. Cancelling a
		// page must not interrupt a shared rotation or lose the new credentials.
		go a.completeRotation(context.WithoutCancel(ctx), owner, f)
	}
	records.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-f.done:
		return f.err
	}
}

func (a *Account) completeRotation(ctx context.Context, owner *login, f *rotation) {
	var err error
	var pair tokens
	if owner.Tokens.RefreshExpires <= time.Now().UnixMilli() {
		err = errAuth
	} else {
		err = a.request(ctx, owner.Server, "POST", "/api/v1/auth/refresh", "", map[string]string{"deviceId": owner.DeviceID, "refreshToken": owner.Tokens.Refresh}, &pair)

	}
	records.Lock()
	defer records.Unlock()
	defer close(f.done)
	delete(flights, owner.DeviceID)
	f.err = a.commitRotation(owner, pair, err)
}

func (a *Account) commitRotation(owner *login, pair tokens, err error) error {
	r, readErr := a.read()
	if readErr != nil {
		return readErr
	}
	if r.Current == nil || r.Current.DeviceID != owner.DeviceID || r.Current.Tokens.Refresh != owner.Tokens.Refresh {
		return errAuth
	}
	if err != nil {
		var remote *failure
		if errors.As(err, &remote) && (remote.retryable || remote.code == "CONNECTION_FAILED" || remote.code == "RATE_LIMITED") || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		r.Previous = &identity{owner.Server, owner.DeviceID, owner.Private}
		r.Current = nil
		if err = a.write(r); err != nil {
			return err
		}
		return errAuth
	}
	r.Current.Tokens = pair
	return a.write(r)
}

// Passing an owner binds a sequence of requests to one device. Refresh always
// stays on the account server, even if the protected call goes to a gateway.
func (a *Account) authorized(ctx context.Context, owner *login, server, method, path string, out any) (*login, error) {
	s, err := a.current()
	if err != nil {
		return nil, err
	}
	if s == nil || owner != nil && s.DeviceID != owner.DeviceID {
		return nil, errAuth
	}
	if s.Tokens.AccessExpires <= time.Now().Add(time.Minute).UnixMilli() {
		if err = a.rotate(ctx, s); err != nil {
			return nil, err
		}
		s, err = a.same(s)
		if err != nil {
			return nil, err
		}
	}
	if server == "" {
		server = s.Server
	}
	err = a.request(ctx, server, method, path, s.Tokens.Access, nil, out)
	var remote *failure
	if errors.As(err, &remote) && remote.status != 403 {
		switch remote.code {
		case "AUTH_INVALID", "TOKEN_EXPIRED", "AUTH_REQUIRED", "ACCOUNT_AUTH_REQUIRED":
			if err = a.rotate(ctx, s); err != nil {
				return nil, err
			}
			s, err = a.same(s)
			if err != nil {
				return nil, err
			}
			err = a.request(ctx, server, method, path, s.Tokens.Access, nil, out)
		}
	}
	if err != nil {
		return nil, err
	}
	return a.same(s)
}

func (a *Account) same(owner *login) (*login, error) {
	s, err := a.current()
	if err != nil {
		return nil, err
	}
	if s == nil || s.DeviceID != owner.DeviceID {
		return nil, errAuth
	}
	return s, nil
}

// Logout always retires the local identity. A failed remote revoke is
// reported separately so an offline user can still sign out.
func (a *Account) Logout(ctx context.Context) (bool, error) {
	s, err := a.current()
	if err != nil {
		return false, err
	}
	revoked := false
	if s != nil {
		if s.Tokens.AccessExpires <= time.Now().UnixMilli() {
			if err = a.rotate(ctx, s); err == nil {
				if updated, e := a.same(s); e == nil {
					s = updated
				}
			}
		}
		revoked = a.request(ctx, s.Server, "DELETE", "/api/v1/devices/self", s.Tokens.Access, nil, nil) == nil
	}
	records.Lock()
	defer records.Unlock()
	r, err := a.read()
	if err != nil {
		return revoked, err
	}
	a.qr = nil
	a.clearPairing()
	if r.Current != nil && (s == nil || s.DeviceID != r.Current.DeviceID) {
		return revoked, nil
	}
	r.Current = nil
	r.Previous = nil
	if len(r.Pins) == 0 {
		return revoked, a.vault().Delete()
	}
	return revoked, a.write(r)
}
