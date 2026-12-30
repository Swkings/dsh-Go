package workshop

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Swkings/dsh-Go/internal/vault"
)

var (
	githubToken  = regexp.MustCompile(`^[A-Za-z0-9_]{1,255}$`)
	githubLogin  = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}$`)
	githubCode   = regexp.MustCompile(`^[A-Z0-9-]{1,32}$`)
	githubClient = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

type author struct {
	ID                            int64
	Login, Token, Worker, Account string
}

func (u author) id() string { return strconv.FormatInt(u.ID, 10) }

type deviceFlow struct {
	id, client, device string
	expires, next      time.Time
	delay              time.Duration
}

type authorState struct {
	mu      sync.Mutex
	store   vault.Store
	flow    *deviceFlow
	preview *submissionPlan
}

func (a *authorState) read() (author, error) {
	if a.store == nil {
		a.store = vault.Record("workshop-author-v1")
	}
	data, err := a.store.Read()
	if err != nil || data == nil {
		return author{}, err
	}
	var u author
	if json.Unmarshal(data, &u) != nil || u.ID < 1 || u.Worker != Origin || u.Account != githubOrigin || !githubLogin.MatchString(u.Login) || !githubToken.MatchString(u.Token) {
		return author{}, vault.ErrInvalid
	}
	return u, nil
}

// Keep the account stable through an island request, including its receipt.
// The caller must not retain the token or expose it to a bound method.
func (l *Library) WithAuthor(fn func(id int64, login, token string) error) error {
	a := &l.author
	if !a.mu.TryLock() {
		return errors.New("workshop_busy")
	}
	defer a.mu.Unlock()
	u, err := a.read()
	if err != nil {
		return err
	}
	return fn(u.ID, u.Login, u.Token)
}

func (l *Library) github(ctx context.Context, path string, fields url.Values, dst any) error {
	req, _ := http.NewRequest("POST", githubOrigin+path, strings.NewReader(fields.Encode()))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return l.request(ctx, req, dst, 64<<10)
}

func (l *Library) login(ctx context.Context, a *authorState, scope string, cmd object) (object, error) {
	if cmd["consent"] != true || cmd["worker"] != Origin || cmd["account"] != githubOrigin {
		return nil, errors.New("workshop_consent_required")
	}
	caps, err := l.capabilities(ctx)
	if err != nil {
		return nil, err
	}
	client := caps.Account.ClientID
	if !githubClient.MatchString(client) {
		return nil, errors.New("workshop_account_unconfigured")
	}
	var code struct {
		Device       string `json:"device_code"`
		User         string `json:"user_code"`
		Verification string `json:"verification_uri"`
		Expires      int    `json:"expires_in"`
		Interval     int
	}
	code.Interval = 5
	if err := l.github(ctx, "/login/device/code", url.Values{"client_id": {client}, "scope": {scope}}, &code); err != nil {
		return nil, err
	}
	if !text(code.Device, 255) || !githubCode.MatchString(code.User) || code.Verification != githubOrigin+"/login/device" || code.Expires < 1 || code.Interval < 1 {
		return nil, authUnavailable
	}
	now := time.Now()
	delay := time.Duration(code.Interval) * time.Second
	f := &deviceFlow{rand.Text(), client, code.Device, now.Add(time.Duration(code.Expires) * time.Second), now.Add(delay), delay}
	a.flow = f
	return object{"flowId": f.id, "userCode": code.User, "expiresAt": f.expires.UnixMilli(), "wait": delay.Milliseconds()}, nil
}

func (l *Library) poll(ctx context.Context, a *authorState, scope, id string) (object, error) {
	f := a.flow
	expired := errors.New("workshop_login_expired")
	if f == nil || f.id != id || !time.Now().Before(f.expires) {
		return nil, expired
	}
	if wait := time.Until(f.next); wait > 0 {
		return object{"wait": wait.Milliseconds() + 1}, nil
	}
	var result struct {
		Token        string `json:"access_token"`
		Scope, Error string
	}
	err := l.github(ctx, "/login/oauth/access_token", url.Values{"client_id": {f.client}, "device_code": {f.device}, "grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}}, &result)
	if err != nil {
		return nil, err
	}
	if result.Error == "authorization_pending" || result.Error == "slow_down" {
		if result.Error == "slow_down" {
			f.delay += 5 * time.Second
		}
		f.next = time.Now().Add(f.delay)
		return object{"wait": f.delay.Milliseconds()}, nil
	}
	a.flow = nil
	switch result.Error {
	case "expired_token":
		return nil, expired
	case "access_denied":
		return nil, errors.New("workshop_login_denied")
	}
	if result.Error != "" || !githubToken.MatchString(result.Token) || result.Scope != scope {
		return nil, authUnavailable
	}
	req, _ := http.NewRequest("GET", "https://api.github.com/user", nil)
	req.Header.Set("Authorization", "Bearer "+result.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	var profile struct {
		ID    int64
		Login string
	}
	if err := l.request(ctx, req, &profile, 64<<10); err != nil {
		return nil, err
	}
	if profile.ID < 1 || !githubLogin.MatchString(profile.Login) {
		return nil, authUnavailable
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	data, _ := json.Marshal(author{profile.ID, profile.Login, result.Token, Origin, githubOrigin})
	if err := a.store.Write(data); err != nil {
		return nil, err
	}
	return object{"ok": true}, nil
}

func (l *Library) authorAction(ctx context.Context, dir, action string, cmd object) (object, error) {
	a := &l.author
	// Serialize auth transitions and mutations, without blocking appearance
	// changes, installation, or reads from the public market.
	if !a.mu.TryLock() {
		return nil, errors.New("workshop_busy")
	}
	defer a.mu.Unlock()
	u, err := a.read()
	if err != nil {
		return nil, err
	}
	if action == "authorSession" {
		out := object{"worker": Origin, "account": githubOrigin}
		if u.ID != 0 {
			out["accountId"], out["login"] = u.id(), u.Login
			plan, err := readPlan(dir, u)
			if err != nil {
				out["problem"] = err.Error()
			} else if plan != nil {
				out["pending"] = plan.public(u)
			}
		}
		return out, nil
	}
	if u.ID == 0 {
		switch action {
		case "authorLogin":
			return l.login(ctx, a, "", cmd)
		case "authorPoll":
			return l.poll(ctx, a, "", str(cmd["flowId"]))
		case "authorCancel":
			if a.flow != nil && a.flow.id == cmd["flowId"] {
				a.flow = nil
			}
			return object{"ok": true}, nil
		}
		return nil, authRequired
	}
	if u.id() != cmd["accountId"] {
		return nil, authRequired
	}
	switch action {
	case "authorLogout":
		a.preview = nil
		return object{"ok": true}, a.store.Delete()
	case "authorForget":
		return discardPlan(dir, u, str(cmd["submissionId"]))
	case "authorRelease":
		if a.preview != nil && a.preview.id(u) == cmd["submissionId"] {
			a.preview = nil
		}
		return object{"ok": true}, nil
	}
	caps, err := l.capabilities(ctx)
	if err != nil {
		return nil, err
	}
	switch action {
	case "authorList":
		return l.submissions(ctx, u, caps, cmd)
	case "authorDetail", "authorWithdraw":
		return l.submission(ctx, dir, u, cmd)
	case "authorPrepare":
		return l.prepare(dir, u, caps, cmd)
	case "authorSubmit", "authorResume":
		return l.submit(ctx, dir, u, caps, cmd)
	}
	return nil, missing
}
