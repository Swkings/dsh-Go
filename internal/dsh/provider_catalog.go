package dsh

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"strings"
)

var (
	providerID       = regexp.MustCompile(`^custom-[a-z0-9]+(-[a-z0-9]+)*$`)
	providerTemplate = regexp.MustCompile(`\$\{credential:([A-Za-z_][A-Za-z0-9_]*)\}`)
)

func providerRef(id string) string {
	return strings.ToUpper(strings.ReplaceAll(id, "-", "_")) + "_API_KEY"
}

type providerCatalog struct {
	ProviderSettings
	taken    map[string]bool
	reserved map[string]bool
}

// Treat a reference outside the exact route that owns it as shared. This
// includes a provider mounted in its own namespace and inactive base layers.
func (p *providerCatalog) reserve(raw any, owner string) {
	switch v := raw.(type) {
	case object:
		for key, value := range v {
			if key == "apiKeyEnv" && providerID.MatchString(owner) && str(value) == providerRef(owner) {
				continue
			}
			p.reserve(value, "")
		}
	case []any:
		for _, item := range v {
			p.reserve(item, "")
		}
	case string:
		if strings.HasPrefix(v, "CUSTOM_") && strings.HasSuffix(v, "_API_KEY") {
			p.reserved[v] = true
		}
		// MCP resolves every template in a transport string through the
		// same Host credential store, including references not yet set.
		for _, match := range providerTemplate.FindAllStringSubmatch(v, -1) {
			p.reserved[match[1]] = true
		}
	}
}

func (p *providerCatalog) collect(views map[string]object) {
	for ns, view := range views {
		for _, layer := range []string{"value", "base", "user"} {
			for key, raw := range obj(view[layer]) {
				if ns != providerNS || key != "providers" {
					p.reserve(raw, "")
					continue
				}
				for id, profile := range obj(raw) {
					p.taken[id] = true
					p.reserve(profile, id)
				}
			}
		}
	}
}

type providerCredential struct{ configured, writable bool }

func (c *Client) providerCredentials(ctx context.Context, refs []string) (map[string]providerCredential, error) {
	result := map[string]providerCredential{}
	// The settings controller caps each credentials/describe call at 64.
	for batch := range slices.Chunk(refs, 64) {
		response, err := c.Call(ctx, "credentials/describe", object{"refs": batch})
		if err != nil {
			return nil, errProviderUnavailable
		}
		for _, ref := range batch {
			entry := obj(obj(response)[ref])
			configured, valid := entry["configured"].(bool)
			writable, known := entry["writable"].(bool)
			if !valid || !known {
				return nil, errProviderUnavailable
			}
			result[ref] = providerCredential{configured, writable}
		}
	}
	return result, nil
}

func (c *Client) providerSnapshot(ctx context.Context) (*providerCatalog, error) {
	views, writable, err := c.settingViews(ctx)
	view := views[providerNS]
	revision, ok := integer(view["revision"])
	profiles := obj(obj(view["value"])["providers"])
	if err != nil || !ok || revision < 0 || revision > 1<<53-1 || profiles == nil || obj(view["base"]) == nil || obj(view["user"]) == nil {
		return nil, errProviderUnavailable
	}
	for _, layer := range []string{"base", "user"} {
		if raw, present := obj(view[layer])["providers"]; present && obj(raw) == nil {
			return nil, errProviderUnavailable
		}
	}
	p := &providerCatalog{
		ProviderSettings: ProviderSettings{
			Revision: revision, Writable: writable && view["writable"] != false, Providers: []ProviderProfile{},
		},
		taken:    map[string]bool{},
		reserved: map[string]bool{},
	}
	p.collect(views)
	for _, secret := range list(view["secrets"]) {
		path := list(obj(secret)["path"])
		if len(path) < 2 || path[0] != "providers" || str(path[1]) == "" {
			return nil, errProviderUnavailable
		}
		id := str(path[1])
		p.taken[id] = true
		p.reserved[providerRef(id)] = true
	}
	raw, err := c.Call(ctx, "llm/listConfigurableProviders", nil)
	directory, ok := raw.([]any)
	if err != nil || !ok {
		return nil, errProviderUnavailable
	}
	owned := map[string]bool{}
	for _, item := range directory {
		row := obj(item)
		id := str(row["provider"])
		if id == "" {
			return nil, errProviderUnavailable
		}
		p.taken[id] = true
		path, addressed := row["settingsPath"].([]any)
		if !addressed || str(row["settingsNs"]) == "" {
			return nil, errProviderUnavailable
		}
		// An explicit [] denotes a separate Loader row, not a dictionary entry.
		if _, duplicate := owned[id]; duplicate {
			return nil, errProviderUnavailable
		}
		owned[id] = row["declared"] == true && row["settingsNs"] == providerNS && len(path) == 2 && path[0] == "providers" && path[1] == id
	}
	base := obj(obj(view["base"])["providers"])
	user := obj(obj(view["user"])["providers"])
	var refs []string
	for _, id := range slices.Sorted(maps.Keys(profiles)) {
		raw := obj(profiles[id])
		entry := obj(user[id])
		ref := providerRef(id)
		if _, inherited := base[id]; inherited || !owned[id] || !providerID.MatchString(id) || !providerLabel(id) ||
			entry["apiKeyEnv"] != ref || raw["apiKeyEnv"] != ref || p.reserved[ref] {
			continue
		}
		row := ProviderProfile{ID: id, Name: str(raw["displayName"]), BaseURL: str(raw["baseURL"]), API: str(raw["api"]), Removable: p.Writable}
		if _, err := providerURL(row.API, row.BaseURL); err != nil || !providerLabel(row.Name) || entry["baseURL"] != row.BaseURL || entry["api"] != row.API {
			continue
		}
		row.Models = providerModels(raw["models"], "input", "")
		if len(row.Models) == 0 {
			continue
		}
		if row.Name == "" {
			row.Name = id
		}
		refs = append(refs, ref)
		p.Providers = append(p.Providers, row)
	}
	credentials, err := c.providerCredentials(ctx, refs)
	if err != nil {
		return nil, err
	}
	for i, ref := range refs {
		entry := credentials[ref]
		p.Providers[i].Configured = entry.configured
		p.Providers[i].KeyWritable = p.Writable && entry.writable
	}
	return p, nil
}

func (c *Client) Providers(ctx context.Context) (*ProviderSettings, error) {
	p, err := c.providerSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	return &p.ProviderSettings, nil
}
