package dsh

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

var (
	providerAssignment = regexp.MustCompile(`^[A-Z][A-Z0-9_]*=[^=]`)
	providerRefText    = regexp.MustCompile(`\b[A-Z][A-Z0-9_]*_API_KEY\b`)
)

func providerLabel(s string) bool {
	return !privacy.UnsafeLabel(s) && !providerRefText.MatchString(s)
}

func providerKey(raw string) (string, error) {
	key := strings.Join(strings.Fields(raw), "")
	if key == "" || providerAssignment.MatchString(key) ||
		len(key) > 1 && strings.ContainsRune("\"'\x60", rune(key[0])) && key[len(key)-1] == key[0] {
		return "", errProviderKey
	}
	for _, c := range key {
		if c < '!' || c > '~' {
			return "", errProviderKey
		}
	}
	return key, nil
}

// Strip only the matching protocol endpoint, never a prefix chosen by the user.
func providerURL(api, address string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(address), "/")
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil ||
		strings.ContainsAny(base, "?#\\") || strings.IndexFunc(base, unicode.IsSpace) >= 0 || !providerLabel(base) || !providerLabel(u.Path) {
		return "", errProviderInvalid
	}
	var suffixes []string
	switch api {
	case "openai-completions":
		suffixes = []string{"/chat/completions"}
	case "openai-responses":
		suffixes = []string{"/responses"}
	case "anthropic-messages":
		suffixes = []string{"/v1/messages", "/messages", "/v1"}
	default:
		return "", errProviderInvalid
	}
	for _, suffix := range suffixes {
		if strings.HasSuffix(strings.ToLower(u.EscapedPath()), suffix) {
			return base[:len(base)-len(suffix)], nil
		}
	}
	return base, nil
}

func (m ProviderModel) valid() bool {
	if m.ID == "" || strings.IndexFunc(m.ID, unicode.IsSpace) >= 0 || !providerLabel(m.ID) || !providerLabel(m.Name) ||
		m.ContextWindow < 0 || m.MaxTokens < 0 || m.ContextWindow > 1<<53-1 || m.MaxTokens > 1<<53-1 {
		return false
	}
	for i, kind := range m.Input {
		if kind != "text" && kind != "image" || slices.Contains(m.Input[:i], kind) {
			return false
		}
	}
	return true
}

func providerModels(raw any, inputField, key string) []ProviderModel {
	models := []ProviderModel{}
	seen := map[string]bool{}
	for _, item := range list(raw) {
		row := obj(item)
		m := ProviderModel{ID: str(row["id"]), Name: str(row["name"])}
		if n, ok := integer(row["maxTokens"]); ok {
			m.MaxTokens = n
		}
		if n, ok := integer(row["contextWindow"]); ok {
			m.ContextWindow = n
		}
		for _, value := range list(row[inputField]) {
			if kind := str(value); (kind == "text" || kind == "image") && !slices.Contains(m.Input, kind) {
				m.Input = append(m.Input, kind)
			}
		}
		if seen[m.ID] || !m.valid() || key != "" && (strings.Contains(m.ID, key) || strings.Contains(m.Name, key)) {
			continue
		}
		seen[m.ID] = true
		models = append(models, m)
	}
	return models
}

// A provider ID here would let the Host attach an existing route's key
// and private headers to a draft URL. The request contains draft inputs only.
func (c *Client) DiscoverProvider(ctx context.Context, api, baseURL, key string) (*ProviderDiscovery, error) {
	base, err := providerURL(api, baseURL)
	if err != nil {
		return nil, err
	}
	request := object{"api": api, "baseURL": base}
	if key != "" {
		key, err = providerKey(key)
		if err != nil {
			return nil, err
		}
		if strings.Contains(base, key) {
			return nil, errProviderInvalid
		}
		request["apiKey"] = key
	}
	const method = "llm/discoverModels"
	ask := func() (any, error) {
		return c.Call(ctx, method, object{"settingsNs": providerNS, "request": request})
	}
	raw, err := ask()
	if remote, ok := errors.AsType[*RemoteError](err); ok && remote.Code == "llm/model-discovery-rejected" && strings.Contains(remote.Message, "answered 404") && api != "anthropic-messages" {
		if u, _ := url.Parse(base); u.Path == "" {
			base += "/v1"
			request["baseURL"] = base
			raw, err = ask()
		}
	}
	if EndpointAbsent(err, method) {
		return nil, errProviderUnavailable
	}
	items, ok := raw.([]any)
	if err != nil || !ok {
		return nil, errProviderDiscovery
	}
	models := providerModels(items, "inputModalities", key)
	if len(items) > 0 && len(models) == 0 {
		return nil, errProviderDiscovery
	}
	return &ProviderDiscovery{BaseURL: base, Models: models}, nil
}
