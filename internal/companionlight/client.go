// Package companionlight runs a text-only conversation directly with the
// service chosen for the companion, without forwarding it through a DSH Host.
package companionlight

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

const (
	AnthropicMessages = "anthropic-messages"
	OpenAICompletions = "openai-completions"
	DeepSeekBaseURL   = "https://api.deepseek.com/anthropic"
	DeepSeekModel     = "deepseek-flash"
)

var (
	ErrInvalid  = errors.New("companion-light/invalid")
	ErrNoKey    = errors.New("companion-light/no-key")
	ErrBadKey   = errors.New("companion-light/bad-key")
	ErrNoModel  = errors.New("companion-light/no-model")
	ErrNoCredit = errors.New("companion-light/no-credit")
	ErrBusy     = errors.New("companion-light/busy")
	ErrNetwork  = errors.New("companion-light/network")
	ErrServer   = errors.New("companion-light/server")
)

type Mind struct {
	API     string `json:"api"`
	BaseURL string `json:"baseURL"`
	Model   string `json:"model"`
	APIKey  string `json:"-"`
}

func (m Mind) String() string   { return "companionlight.Mind{…}" }
func (m Mind) GoString() string { return m.String() }

type Line struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// Counts belong to the last cumulative usage frame. Missing fields are
// distinct from reported zeroes. No raw provider fields cross the boundary.
type Usage struct {
	InputUncached   *int64 `json:"inputUncached,omitempty"`
	InputCacheRead  *int64 `json:"inputCacheRead,omitempty"`
	InputCacheWrite *int64 `json:"inputCacheWrite,omitempty"`
	OutputTokens    *int64 `json:"outputTokens,omitempty"`
	Complete        bool   `json:"complete"`
	HTTPStatus      int    `json:"httpStatus,omitempty"`
	Terminal        string `json:"terminal,omitempty"`
	StopReason      string `json:"stopReason,omitempty"`
}

func DeepSeek() Mind {
	return Mind{API: AnthropicMessages, BaseURL: DeepSeekBaseURL, Model: DeepSeekModel}
}

func (m Mind) Endpoint() (string, error) {
	u, err := m.target()
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

func (m Mind) target() (*url.URL, error) {
	base := strings.TrimSpace(m.BaseURL)
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(base, "?#") ||
		strings.IndexFunc(base, unicode.IsSpace) >= 0 || strings.TrimSpace(m.Model) == "" ||
		strings.IndexFunc(m.Model, unicode.IsSpace) >= 0 {
		return nil, ErrInvalid
	}
	local := strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback()
	if u.Scheme != "https" && !(local && u.Scheme == "http") {
		return nil, ErrInvalid
	}
	path := strings.TrimRight(u.EscapedPath(), "/")
	switch m.API {
	case AnthropicMessages:
		path = messagesSuffix.ReplaceAllString(path, "")
		path = strings.TrimSuffix(path, "/v1") + "/v1/messages"
	case OpenAICompletions:
		path = chatSuffix.ReplaceAllString(path, "") + "/chat/completions"
	default:
		return nil, ErrInvalid
	}
	u.Host = strings.ToLower(u.Host)
	u.RawPath = path
	u.Path, _ = url.PathUnescape(path)
	return u, nil
}

var (
	messagesSuffix = regexp.MustCompile(`(?i)/(v1/)?messages$`)
	chatSuffix     = regexp.MustCompile(`(?i)/chat/completions$`)
	assignment     = regexp.MustCompile(`^[A-Z][A-Z0-9_]*=[^=]`)
)

func (m Mind) Validate() error {
	_, err := m.service()
	return err
}

func (m Mind) service() (*url.URL, error) {
	u, err := m.target()
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(m.APIKey)
	if key == "" && u.Hostname() == "api.deepseek.com" {
		return nil, ErrNoKey
	}
	if assignment.MatchString(key) || len(key) > 1 && strings.ContainsRune("\"'`", rune(key[0])) && key[0] == key[len(key)-1] {
		return nil, ErrBadKey
	}
	for _, r := range key {
		if r < '!' || r > '~' {
			return nil, ErrBadKey
		}
	}
	return u, nil
}
