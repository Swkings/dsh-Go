package share

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const hostedOrigin = "https://go.chimneys.ai"
const maxBlob = 20 << 20

var (
	hostedID      = regexp.MustCompile(`^[0-9A-Za-z]{10}$`)
	hostedToken   = regexp.MustCompile(`^[0-9A-Za-z_-]{16,128}$`)
	hostedURL     = regexp.MustCompile(`(?i:https|dshgo)://(?i:go\.chimneys\.ai|go\.dshtui\.com)/c/([0-9A-Za-z]{10})/?#k=([0-9A-Za-z_-]{43})`)
	hostedGone    = errors.New("hosted/gone")
	hostedNetwork = errors.New("hosted/network")
	// Once a POST is dispatched, a missing receipt does not imply a failed upload.
	hostedUnknown = errors.New("hosted/unknown")
)

func (h *Hosted) request(ctx context.Context, method, path string, blob []byte, token string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, hostedOrigin+"/api/v1/c"+path, bytes.NewReader(blob))
	if err != nil {
		return nil, brokenLink
	}
	lost := hostedNetwork
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/octet-stream")
		lost = hostedUnknown
	}
	if method == http.MethodDelete {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := http.Client{
		Transport:     h.transport,
		Timeout:       90 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, lost
	}
	defer res.Body.Close()
	code := res.StatusCode
	if method == http.MethodDelete && (code == 204 || code == 404) {
		return nil, nil
	}
	if method == http.MethodPost && code == 201 || method == http.MethodGet && code == 200 {
		limit := int64(maxBlob)
		if method == http.MethodPost {
			limit = 64 << 10 // Small JSON receipt.
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
		if err != nil || int64(len(body)) > limit {
			if method == http.MethodGet && int64(len(body)) > limit {
				return nil, tooLarge
			}
			return nil, lost
		}
		return body, nil
	}
	switch code {
	case 413:
		return nil, tooLarge
	case 429:
		return nil, errors.New("hosted/rate-limited")
	case 404:
		return nil, hostedGone
	case 401, 403:
		return nil, errors.New("hosted/forbidden")
	}
	if code >= 500 || code < 300 {
		return nil, lost
	}
	return nil, errors.New("hosted/rejected")
}

func (h *Hosted) upload(ctx context.Context, file []byte, title, ttl string) (hostedRecord, error) {
	blob, key, err := sealHosted(file)
	if err != nil {
		return hostedRecord{}, err
	}
	created := time.Now().UnixMilli()
	body, err := h.request(ctx, http.MethodPost, "?ttl="+ttl, blob, "")
	if err != nil {
		return hostedRecord{}, err
	}
	var receipt struct {
		ID          string     `json:"id"`
		DeleteToken string     `json:"deleteToken"`
		ExpiresAt   *time.Time `json:"expiresAt"`
	}
	if json.Unmarshal(body, &receipt) != nil || !hostedID.MatchString(receipt.ID) || !hostedToken.MatchString(receipt.DeleteToken) || (receipt.ExpiresAt == nil) != (ttl == "forever") {
		return hostedRecord{}, hostedUnknown
	}
	item := HostedItem{ID: receipt.ID, Title: title, TTL: ttl, CreatedAt: created}
	if receipt.ExpiresAt != nil {
		item.ExpiresAt = receipt.ExpiresAt.UnixMilli()
	}
	return hostedRecord{HostedItem: item, Key: key, DeleteToken: receipt.DeleteToken}, nil
}

// OpenClipboard accepts both original link schemes and the pre-migration host.
// Only the identifier can enter the HTTP path. Never send a pasted URL.
func (h *Hosted) OpenClipboard(ctx context.Context, value string) (*Replay, error) {
	text := strings.TrimSpace(value)
	match := hostedURL.FindStringSubmatch(text)
	if match == nil || match[0] != text {
		return nil, brokenLink
	}
	if _, err := base64.RawURLEncoding.Strict().DecodeString(match[2]); err != nil {
		return nil, brokenLink
	}
	return h.download(ctx, match[1], match[2])
}

func (h *Hosted) download(ctx context.Context, id, key string) (*Replay, error) {
	blob, err := h.request(ctx, http.MethodGet, "/"+id, nil, "")
	if err != nil {
		return nil, err
	}
	file, err := openHosted(blob, key)
	if err != nil {
		return nil, err
	}
	return Decode(file)
}
