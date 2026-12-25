package account

import (
	"context"
	"crypto/rand"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Provider struct {
	ID   string `json:"id"`
	Name string `json:"displayName"`
	path string
}

type QR struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	ExpiresAt int64  `json:"expiresAt"`
}

type challenge struct {
	QR
	server, name, provider, code string
}

var (
	providerID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)
	errExpired = errors.New("LOGIN_EXPIRED")
)

func authPath(path string) bool {
	p, _, _ := strings.Cut(path, "?")
	if !strings.HasPrefix(p, "/api/v1/auth/") || strings.Contains(p, "%") || strings.ContainsAny(path, "\\# \t\r\n") {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	_, err := url.Parse(path)
	return err == nil
}

func (a *Account) Providers(ctx context.Context, server string) ([]Provider, error) {
	host, err := origin(server)
	if err != nil {
		return nil, err
	}
	var reply struct {
		Items []struct {
			ID, DisplayName, StartURL string
			QRStartURL                *string
		}
	}
	err = a.request(ctx, host, "GET", "/api/v1/auth/oauth/providers", "", nil, &reply)
	if f, ok := err.(*failure); ok && f.status == 404 {
		return a.legacyProviders(ctx, host)
	}
	if err != nil {
		return nil, err
	}
	if reply.Items == nil {
		return nil, errInvalid
	}
	seen := map[string]bool{}
	var providers []Provider
	for _, p := range reply.Items {
		if !providerID.MatchString(p.ID) || seen[p.ID] || strings.TrimSpace(p.DisplayName) == "" || len([]rune(p.DisplayName)) > 128 || !authPath(p.StartURL) {
			return nil, errInvalid
		}
		seen[p.ID] = true
		if p.QRStartURL != nil {
			if !authPath(*p.QRStartURL) {
				return nil, errInvalid
			}
			providers = append(providers, Provider{p.ID, p.DisplayName, *p.QRStartURL})
		}
	}
	return providers, nil
}

func (a *Account) legacyProviders(ctx context.Context, server string) ([]Provider, error) {
	var providers []Provider
	for _, p := range []Provider{{"zhihu", "知乎", "/api/v1/auth/oauth/status"}, {"github", "GitHub", "/api/v1/auth/oauth/github/status"}} {
		var result struct{ Configured bool }
		err := a.request(ctx, server, "GET", p.path, "", nil, &result)
		if f, ok := err.(*failure); ok && f.status == 404 {
			continue
		}
		if err != nil {
			return nil, err
		}
		if result.Configured {
			p.path = "/api/v1/auth/oauth/qr/start?provider=" + p.ID
			providers = append(providers, p)
		}
	}
	return providers, nil
}

func (a *Account) StartQR(ctx context.Context, server, name, provider string) (QR, error) {
	host, err := origin(server)
	if err != nil {
		return QR{}, err
	}
	if err = a.canLogin(name); err != nil {
		return QR{}, err
	}
	list, err := a.Providers(ctx, host)
	if err != nil {
		return QR{}, err
	}
	var path string
	for _, p := range list {
		if p.ID == provider {
			path = p.path
			break
		}
	}
	if path == "" {
		return QR{}, errors.New("OAUTH_PROVIDER_UNAVAILABLE")
	}
	var data struct {
		QRID, ScanURL, Provider string
		ExpiresIn               int64
	}
	if err = a.request(ctx, host, "POST", path, "", struct{}{}, &data); err != nil {
		return QR{}, err
	}
	u, err := url.Parse(data.ScanURL)
	if err != nil || u.User != nil || u.Scheme+"://"+u.Host != host || len(data.QRID) < 20 || data.Provider != "" && data.Provider != provider || data.ExpiresIn < 1 {
		return QR{}, errInvalid
	}
	qr := QR{rand.Text(), data.ScanURL, time.Now().Add(time.Second * time.Duration(data.ExpiresIn)).UnixMilli()}
	records.Lock()
	defer records.Unlock()
	a.qr = &challenge{qr, host, name, provider, data.QRID}
	return qr, nil
}

func (a *Account) AwaitQR(ctx context.Context, id string) error {
	records.Lock()
	current := a.qr
	if current == nil || current.ID != id {
		records.Unlock()
		return errExpired
	}
	a.qr = nil
	records.Unlock()
	ctx, cancel := context.WithDeadline(ctx, time.UnixMilli(current.ExpiresAt))
	defer cancel()
	for {
		var data struct{ Status, Token string }
		err := a.request(ctx, current.server, "GET", "/api/v1/auth/oauth/qr/"+url.PathEscape(current.code), "", nil, &data)
		if err == nil {
			switch data.Status {
			case "expired":
				return errExpired
			case "pending":
			case "complete":
				if !validToken(data.Token) {
					return errInvalid
				}
				var user struct{ Account string }
				if err = a.request(ctx, current.server, "GET", "/api/v1/auth/me", data.Token, nil, &user); err != nil {
					return err
				}
				return a.register(ctx, current.server, current.name, user.Account, data.Token, current.provider)
			default:
				return errInvalid
			}
		} else if f, ok := err.(*failure); !ok || !f.retryable {
			if errors.Is(err, context.DeadlineExceeded) {
				return errExpired
			}
			return err
		}
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.Canceled) {
				return ctx.Err()
			}
			return errExpired
		case <-time.After(2 * time.Second):
		}
	}
}
