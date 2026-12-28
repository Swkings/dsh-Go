package dsh

import (
	"context"
	"errors"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var providerWords = regexp.MustCompile(`[a-z0-9]+`)

func providerSlug(text string) string {
	words := providerWords.FindAllString(strings.ToLower(text), -1)
	slug := strings.Join(words, "-")
	return strings.TrimRight(slug[:min(len(slug), 24)], "-")
}

func providerStem(name, host string) string {
	slug := providerSlug(name)
	if slug == "" {
		parts := strings.Split(host, ".")
		if _, err := strconv.Atoi(parts[len(parts)-1]); len(parts) > 1 && err != nil {
			parts = parts[:len(parts)-1]
		}
		if len(parts) > 1 && (parts[0] == "www" || parts[0] == "api") {
			parts = parts[1:]
		}
		slug = providerSlug(strings.Join(parts, "-"))
	}
	if slug == "" {
		slug = uuid()[:4]
	}
	return "custom-" + slug
}

func (c *Client) providerEdit(ctx context.Context, revision int64) (*providerCatalog, error) {
	p, err := c.providerSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	if p.Revision != revision {
		return nil, errProviderConflict
	}
	if !p.Writable {
		return nil, errProviderReadOnly
	}
	return p, nil
}

func (p *ProviderSettings) find(id string) *ProviderProfile {
	for i := range p.Providers {
		if p.Providers[i].ID == id {
			return &p.Providers[i]
		}
	}
	return nil
}

func providerFailure(method string, err error) error {
	if EndpointAbsent(err, method) {
		return errProviderUnavailable
	}
	if remote, ok := errors.AsType[*RemoteError](err); ok {
		switch remote.Code {
		case "settings/conflict":
			return errProviderConflict
		case "credential/rejected", "settings/rejected", "gateway/bad-request":
			return errProviderRejected
		}
	}
	return errProviderUnverified
}

func (c *Client) providerMutation(ctx context.Context, revision int64, op object) (*providerCatalog, error) {
	const method = "settings/mutate"
	receipt, err := c.Call(ctx, method, object{"ns": providerNS, "expectedRevision": revision, "ops": []object{op}})
	if err != nil {
		return nil, providerFailure(method, err)
	}
	next, ok := integer(obj(receipt)["revision"])
	after, err := c.providerSnapshot(ctx)
	if err != nil || !ok || obj(receipt)["ns"] != providerNS || next <= revision || after.Revision != next {
		return nil, errProviderUnverified
	}
	return after, nil
}

// Deleting a profile leaves its key on the Host. Even if the name is
// available again, a new destination must never inherit that credential.
func (c *Client) freshProvider(ctx context.Context, p *providerCatalog, stem string) (string, error) {
	id := stem
	for n := 2; p.taken[id] || p.reserved[providerRef(id)]; n++ {
		id = stem + "-" + strconv.Itoa(n)
	}
	// If the predictable reference is already in use, try a fresh one
	// rather than enumerating arbitrary credentials on the Host.
	for _, id := range []string{id, stem + "-" + uuid()[:8]} {
		ref := providerRef(id)
		if p.taken[id] || p.reserved[ref] {
			continue
		}
		credentials, err := c.providerCredentials(ctx, []string{ref})
		if err != nil {
			return "", err
		}
		if credentials[ref].configured {
			continue
		}
		if !credentials[ref].writable {
			return "", errProviderReadOnly
		}
		return id, nil
	}
	return "", errProviderConflict
}

func (c *Client) CreateProvider(ctx context.Context, revision int64, draft ProviderDraft) (*ProviderSettings, error) {
	address, err := providerURL(draft.API, draft.BaseURL)
	if err != nil {
		return nil, err
	}
	u, _ := url.Parse(address)
	name := strings.TrimSpace(draft.Name)
	stem := providerStem(name, u.Hostname())
	if name == "" {
		name = u.Hostname()
	}
	if !providerLabel(name) || !providerLabel(stem) || len(draft.Models) == 0 {
		return nil, errProviderInvalid
	}
	seen := map[string]bool{}
	for _, m := range draft.Models {
		if !m.valid() || seen[m.ID] {
			return nil, errProviderInvalid
		}
		seen[m.ID] = true
	}
	p, err := c.providerEdit(ctx, revision)
	if err != nil {
		return nil, err
	}
	id, err := c.freshProvider(ctx, p, stem)
	if err != nil {
		return nil, err
	}
	value := object{"api": draft.API, "baseURL": address, "displayName": name, "models": draft.Models, "apiKeyEnv": providerRef(id)}
	after, err := c.providerMutation(ctx, revision, object{"op": "set", "path": []string{"providers", id}, "value": value})
	if err != nil {
		return nil, err
	}
	row := after.find(id)
	if row == nil || row.Configured || row.Name != name || row.BaseURL != address || row.API != draft.API ||
		!slices.EqualFunc(row.Models, draft.Models, func(a, b ProviderModel) bool {
			return a.ID == b.ID && a.Name == b.Name && a.ContextWindow == b.ContextWindow && a.MaxTokens == b.MaxTokens && slices.Equal(a.Input, b.Input)
		}) {
		return nil, errProviderUnverified
	}
	after.CreatedID = id
	return &after.ProviderSettings, nil
}

func (c *Client) RemoveProvider(ctx context.Context, revision int64, id string) (*ProviderSettings, error) {
	p, err := c.providerEdit(ctx, revision)
	if err != nil {
		return nil, err
	}
	if row := p.find(id); row == nil || !row.Removable {
		return nil, errProviderConflict
	}
	after, err := c.providerMutation(ctx, revision, object{"op": "unset", "path": []string{"providers", id}})
	if err != nil {
		return nil, err
	}
	if after.taken[id] {
		return nil, errProviderUnverified
	}
	return &after.ProviderSettings, nil
}

func (c *Client) SetProviderKey(ctx context.Context, revision int64, id, key string) (*ProviderSettings, error) {
	value, err := providerKey(key)
	if err != nil {
		return nil, err
	}
	return c.changeProviderKey(ctx, revision, id, value)
}

func (c *Client) RemoveProviderKey(ctx context.Context, revision int64, id string) (*ProviderSettings, error) {
	return c.changeProviderKey(ctx, revision, id, "")
}

// Credential RPCs have no revision parameter. Check profile ownership on
// both sides of the single write, and never resend an uncertain operation.
func (c *Client) changeProviderKey(ctx context.Context, revision int64, id, value string) (*ProviderSettings, error) {
	p, err := c.providerEdit(ctx, revision)
	if err != nil {
		return nil, err
	}
	row := p.find(id)
	if row == nil {
		return nil, errProviderConflict
	}
	if !row.KeyWritable {
		return nil, errProviderReadOnly
	}
	method := "credentials/unset"
	args := object{"ref": providerRef(id)}
	if value != "" {
		method = "credentials/set"
		args["value"] = value
	} else if !row.Configured {
		return &p.ProviderSettings, nil
	}
	if _, err := c.Call(ctx, method, args); err != nil {
		return nil, providerFailure(method, err)
	}
	after, err := c.Providers(ctx)
	if err != nil || after.Revision != revision {
		return nil, errProviderUnverified
	}
	row.Configured = value != ""
	if !reflect.DeepEqual(row, after.find(id)) {
		return nil, errProviderUnverified
	}
	return after, nil
}
