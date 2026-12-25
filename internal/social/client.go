package social

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const defaultOrigin = "https://go.chimneys.ai"

var (
	errOffline     = errors.New("social/offline")
	errLimited     = errors.New("social/rateLimited")
	errMailboxFull = errors.New("social/mailboxFull")
	errGone        = errors.New("social/neighborGone")
	validFishID    = regexp.MustCompile(`^[a-f0-9]{20}$`)
)

type Frame struct {
	ID   string
	At   int64
	Body []byte
}

type Client struct {
	origin   string
	now      func() time.Time
	mu       sync.Mutex
	lastTime int64
	cooldown time.Time
}

func NewClient(origin string) *Client {
	return &Client{origin: strings.TrimRight(origin, "/")}
}

func (c *Client) PutCard(ctx context.Context, self *Identity, card SignedCard) error {
	verified, err := VerifyCard(card.Canonical)
	if err != nil || verified.Card.FishID != self.FishID || verified.PublicKey != self.PublicKey || verified.SigningKey != self.SigningKey {
		return errCard
	}
	if err := verified.Card.Validate(); err != nil {
		return err
	}
	_, err = c.request(ctx, "PUT", "/api/fish/v1/"+self.FishID+"/card", self, []byte(verified.Canonical))
	return err
}

func (c *Client) GetCard(ctx context.Context, fishID string) (*SignedCard, error) {
	if !validFishID.MatchString(fishID) {
		return nil, errCard
	}
	data, err := c.request(ctx, "GET", "/api/fish/v1/"+fishID+"/card", nil, nil)
	if err == errGone {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	card, err := VerifyCard(string(data))
	if err != nil || card.Card.FishID != fishID {
		return nil, errCard
	}
	return &card, nil
}

func (c *Client) DeleteCard(ctx context.Context, self *Identity) error {
	_, err := c.request(ctx, "DELETE", "/api/fish/v1/"+self.FishID+"/card", self, nil)
	if err == errGone {
		return nil
	}
	return err
}

func (c *Client) PostMail(ctx context.Context, fishID string, frame []byte) error {
	if !validFishID.MatchString(fishID) || len(frame) == 0 {
		return errMail
	}
	if len(frame) > MaxMailBytes {
		return errSize
	}
	_, err := c.request(ctx, "POST", "/api/fish/v1/"+fishID+"/mail", nil, frame)
	return err
}

func (c *Client) FetchMail(ctx context.Context, self *Identity) ([]Frame, error) {
	data, err := c.request(ctx, "GET", "/api/fish/v1/"+self.FishID+"/mail", self, nil)
	if err != nil {
		return nil, err
	}
	var page struct {
		Frames []json.RawMessage `json:"frames"`
	}
	if !utf8.Valid(data) || json.Unmarshal(data, &page) != nil || page.Frames == nil {
		return nil, errOffline
	}
	out := make([]Frame, 0, len(page.Frames))
	for _, raw := range page.Frames {
		var item struct {
			ID   *string
			At   *int64
			Body string
		}
		err := json.Unmarshal(raw, &item)
		if item.ID == nil {
			continue
		}
		f := Frame{ID: *item.ID}
		if item.At != nil {
			f.At = *item.At
		}
		// Keep an identified, corrupt item as empty ciphertext so the owner
		// can acknowledge it separately without starving the rest of the queue.
		if err == nil && item.At != nil && validStamp(*item.At) && len(item.Body) <= base64.RawURLEncoding.EncodedLen(MaxMailBytes) {
			f.Body = decode(item.Body, base64.RawURLEncoding.DecodedLen(len(item.Body)))
		}
		out = append(out, f)
	}
	return out, nil
}

func (c *Client) AckMail(ctx context.Context, self *Identity, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	body, _ := json.Marshal(map[string][]string{"ids": ids})
	if len(body) > 4<<20 {
		return errSize
	}
	_, err := c.request(ctx, "POST", "/api/fish/v1/"+self.FishID+"/mail/ack", self, body)
	return err
}

func (c *Client) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func (c *Client) MailCoolingDown() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.clock().Before(c.cooldown)
}

func (c *Client) rememberRetry(header string) {
	seconds, err := strconv.ParseInt(header, 10, 64)
	if err != nil || seconds <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	until := c.clock().Add(time.Duration(min(seconds, 3600)) * time.Second)
	if until.After(c.cooldown) {
		c.cooldown = until
	}
}

// Ed25519 is deterministic, so repeated calls in a millisecond need distinct
// timestamps. A clock reset beyond the Worker's replay window retires the old one.
func (c *Client) signatureTime() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.clock().UnixMilli()
	if now <= c.lastTime && c.lastTime-now < 300000 {
		now = c.lastTime + 1
	}
	c.lastTime = now
	return strconv.FormatInt(now, 10)
}

func (c *Client) request(ctx context.Context, method, path string, self *Identity, body []byte) ([]byte, error) {
	origin := c.origin
	if origin == "" {
		origin = defaultOrigin
	}
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		(u.Scheme != "https" && !(u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback())) {
		return nil, errOffline
	}
	req, err := http.NewRequestWithContext(ctx, method, origin+path, bytes.NewReader(body))
	if err != nil {
		return nil, errOffline
	}
	postMail := method == "POST" && strings.HasSuffix(path, "/mail")
	if postMail {
		req.Header.Set("Content-Type", "application/octet-stream")
	} else if body != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	if self != nil {
		stamp := c.signatureTime()
		digest := sha256.Sum256(body)
		signed := "dsh.fish.req.v1\n" + method + "\n" + path + "\n" + stamp + "\n" + hex.EncodeToString(digest[:])
		req.Header.Set("X-Fish-Key", self.SigningKey)
		req.Header.Set("X-Fish-Time", stamp)
		req.Header.Set("X-Fish-Sig", self.sign([]byte(signed)))
	}
	client := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, errOffline
	}
	defer res.Body.Close()
	// A mailbox can hold up to 65,536 one-byte frames, each with a UUID,
	// timestamp and base64url body. Card and pulse responses are much smaller.
	limit := int64(16 << 10)
	if method == "GET" && strings.HasSuffix(path, "/mail") {
		limit = 6 << 20
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errOffline
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return data, nil
	}
	var reply struct{ Error string }
	if json.Unmarshal(data, &reply) != nil {
		reply.Error = ""
	}
	switch {
	case reply.Error == "mailbox_full":
		return nil, errMailboxFull
	case reply.Error == "rate_limited" || res.StatusCode == http.StatusTooManyRequests:
		if postMail && reply.Error == "rate_limited" {
			c.rememberRetry(res.Header.Get("Retry-After"))
		}
		return nil, errLimited
	case res.StatusCode == http.StatusNotFound:
		return nil, errGone
	default:
		return nil, errOffline
	}
}
