package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Keep raw model errors, paths and any provider-specific credentials out of
// the WebView. Host catalog and follow use the same snapshot schema.
type SpeechCatalog struct {
	Providers          []SpeechProvider `json:"providers"`
	Selection          SpeechSelection  `json:"selection"`
	MaxAudioBytes      int              `json:"maxAudioBytes"`
	MaxDurationSeconds float64          `json:"maxDurationSeconds"`
}

type SpeechSelection struct {
	Mode       string `json:"mode"`
	ProviderID string `json:"providerId"`
	Language   string `json:"language"`
}

type SpeechProvider struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Location        string            `json:"location"`
	Languages       []string          `json:"languages"`
	DownloadSources []string          `json:"downloadSources"`
	Preparation     SpeechPreparation `json:"preparation"`
}

type SpeechPreparation struct {
	Phase          string         `json:"phase"`
	Step           string         `json:"step"`
	CompletedBytes int64          `json:"completedBytes"`
	TotalBytes     int64          `json:"totalBytes"`
	Reason         string         `json:"reason"`
	Download       *SpeechFailure `json:"download,omitempty"`
}

type SpeechFailure struct {
	Reason string `json:"reason"`
	Status int    `json:"status"`
}

func speechCatalog(v any) (*SpeechCatalog, error) {
	data, err := json.Marshal(v)
	cat := &SpeechCatalog{MaxAudioBytes: 4 << 20, MaxDurationSeconds: 120}
	if err != nil || json.Unmarshal(data, cat) != nil || cat.Providers == nil || cat.MaxAudioBytes < 46 || cat.MaxDurationSeconds <= 0 {
		return nil, errProtocol
	}
	for i := range cat.Providers {
		p := &cat.Providers[i]
		if p.ID == "" {
			return nil, errProtocol
		}
		if p.Name == "" {
			p.Name = p.ID
		}
		if p.Location == "" {
			p.Location = "host-local"
		}
		if p.Preparation.Phase == "" {
			p.Preparation.Phase = "ready"
		}
		// Only public origins belong in the download picker.
		sources := p.DownloadSources[:0]
		for _, source := range p.DownloadSources {
			u, err := url.Parse(source)
			if err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil &&
				(u.Path == "" || u.Path == "/") && u.RawQuery == "" && u.Fragment == "" {
				sources = append(sources, source)
			}
		}
		p.DownloadSources = sources
	}
	return cat, nil
}

func (c *Client) SpeechCatalog(ctx context.Context) (*SpeechCatalog, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	v, err := c.Call(ctx, "speech/catalog", nil)
	if err != nil {
		const method = "speech/catalog"
		e, remote := errors.AsType[*RemoteError](err)
		if EndpointAbsent(err, method) || (c.tunnel != nil && remote && e.Code == "gateway/lookup-not-found" && (e.endpoint == "" || e.endpoint == method)) {
			return nil, nil
		}
		return nil, err
	}
	return speechCatalog(v)
}

func (c *Client) SpeechFollow(ctx context.Context, emit func(*SpeechCatalog)) error {
	return c.stream(ctx, "speech/follow", object{}, nil, "", func(d delivery) error {
		cat, err := speechCatalog(d.item)
		if err == nil {
			emit(cat)
		}
		return err
	})
}

func (c *Client) SpeechPrepare(ctx context.Context, provider, source string) error {
	args := object{"providerId": provider}
	if source != "" {
		args["options"] = object{"downloadSource": source}
	}
	_, err := c.Call(ctx, "speech/prepare", args)
	return err
}

func (c *Client) SpeechCancelPreparation(ctx context.Context, provider string) error {
	_, err := c.Call(ctx, "speech/cancelPreparation", object{"providerId": provider})
	return err
}

func (c *Client) SpeechConfigure(ctx context.Context, provider, language string) error {
	patch := object{}
	if provider != "" {
		patch["providerId"] = provider
	}
	if language != "" {
		patch["language"] = language
	}
	_, err := c.Call(ctx, "speech/configure", object{"patch": patch})
	return err
}

var ErrSpeechChanged = errors.New("speech/target-changed")

// Never let a new automatic selection silently move a recording to the cloud.
// The exact provider and location shown at confirmation must still apply.
func (c *Client) SpeechTranscribe(ctx context.Context, provider, location, language, encoded string) (string, error) {
	if location == "bridge" && provider == "deepseek" {
		return c.bridgeTranscribe(ctx, encoded)
	}
	catalog, err := c.SpeechCatalog(ctx)
	if err != nil {
		return "", err
	}
	return c.transcribe(ctx, catalog, provider, location, language, encoded)
}

func (c *Client) transcribe(ctx context.Context, catalog *SpeechCatalog, provider, location, language, encoded string) (string, error) {
	if catalog == nil || catalog.Selection.ProviderID != provider || catalog.Selection.Language != language ||
		(location != "host-local" && location != "cloud") {
		return "", ErrSpeechChanged
	}
	for _, p := range catalog.Providers {
		if p.ID != provider || p.Location != location {
			continue
		}
		switch p.Preparation.Phase {
		case "ready", "waking", "standby":
		default:
			return "", errors.New("speech/unavailable")
		}
		if _, err := speechWave(encoded, catalog.MaxAudioBytes, catalog.MaxDurationSeconds); err != nil {
			return "", err
		}
		request := object{"audioBase64": encoded, "providerId": provider}
		if language != "" {
			request["language"] = language
		}
		// Inference may outlive the ordinary 30 second HTTP timeout.
		if c.http != nil {
			c = &Client{base: c.base, cookie: c.cookie, life: c.life, http: c.speechHTTP(3 * time.Minute)}
		}
		v, err := c.Call(ctx, "speech/transcribe", object{"request": request})
		if err != nil {
			return "", err
		}
		text, ok := obj(v)["text"].(string)
		if !ok {
			return "", errProtocol
		}
		return strings.TrimSpace(text), nil
	}
	return "", ErrSpeechChanged
}

func (c *Client) speechHTTP(timeout time.Duration) *http.Client {
	return &http.Client{Transport: c.http.Transport, CheckRedirect: c.http.CheckRedirect, Timeout: timeout}
}
