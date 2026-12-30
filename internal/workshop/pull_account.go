package workshop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/vault"
)

// The PR identity shares GitHub's device flow, never the Workshop credential.
// Only the anonymous capabilities request goes to the Workshop. Its submission
// routes cannot access this account or its broader scope.
type PullAccount struct{ state authorState }

func NewPullAccount(store vault.Store) *PullAccount {
	return &PullAccount{state: authorState{store: store}}
}

// The desktop service serializes PR reads and account changes. A nil account
// means this platform only offers anonymous reads.
func (p *PullAccount) Credentials() (login, token string, err error) {
	if p == nil {
		return "", "", nil
	}
	if p.state.store == nil {
		return "", "", vault.ErrUnavailable
	}
	u, err := p.state.read()
	return u.Login, u.Token, err
}

func (p *PullAccount) Change(ctx context.Context, l *Library, action, id string, consent bool) (map[string]any, error) {
	if p == nil || p.state.store == nil {
		return nil, authUnavailable
	}
	a := &p.state
	switch action {
	case "logout":
		user, err := a.read()
		if err != nil {
			return nil, err
		}
		if user.ID == 0 || user.Login != id {
			return nil, authRequired
		}
		a.flow = nil
		return object{"ok": true}, a.store.Delete()
	case "login":
		u, err := a.read()
		if err != nil {
			return nil, err
		}
		if u.ID != 0 {
			return nil, authRequired
		}
		return l.login(ctx, a, "repo", object{"worker": Origin, "account": githubOrigin, "consent": consent})
	case "poll":
		result, err := l.poll(ctx, a, "repo", id)
		// A dismissed device flow must not leave a login if cancellation
		// arrived during the keychain write.
		if err == nil && result["ok"] == true && ctx.Err() != nil {
			if remove := a.store.Delete(); remove != nil {
				return nil, remove
			}
			return nil, ctx.Err()
		}
		return result, err
	case "cancel":
		if a.flow != nil && a.flow.id == id {
			a.flow = nil
		}
		return object{"ok": true}, nil
	}
	return nil, missing
}
