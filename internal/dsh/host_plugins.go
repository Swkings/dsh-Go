package dsh

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

var (
	errPluginsUnavailable = errors.New("plugins/unavailable")
	errPluginsUnverified  = errors.New("plugins/unverified")
	errPluginsStale       = errors.New("plugins/stale")
	errPluginsBusy        = errors.New("plugins/busy")
	errPluginsDenied      = errors.New("plugins/denied")
)

// A bundle is addressed by package name, but the same module may appear
// under several Loader entries. Never derive an entry ID from its module.
type HostPlugin struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Description     string `json:"description,omitempty"`
	Version         string `json:"version,omitempty"`
	Enabled         bool   `json:"enabled"`
	Installed       bool   `json:"installed"`
	ArchiveConflict bool   `json:"archiveConflict,omitempty"`
	FiberPhase      string `json:"fiberPhase,omitempty"`
	ReadOnlyReason  string `json:"readOnlyReason,omitempty"`
	Issue           string `json:"issue,omitempty"`
	Revision        string `json:"revision"`
	identity        string
}

type HostPlugins struct {
	Items       []HostPlugin `json:"items"`
	Application string       `json:"application,omitempty"`
	Issue       string       `json:"issue,omitempty"`
}

// Package manager diagnostics may include paths, registry addresses,
// credentials and logs. Retain the public reason codes only.
func pluginIssue(raw any) string {
	if raw == nil {
		return ""
	}
	switch code := str(obj(raw)["code"]); code {
	case "management-required", "unaddressable", "unknown-plugin", "not-bundle", "bundle-in-use", "incompatible-version", "unsupported-platform":
		return code
	default:
		return "operation-error"
	}
}

func pluginKey(fields ...any) string {
	data, _ := json.Marshal(fields)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func hostPlugin(raw object, bundles bool) (HostPlugin, bool) {
	enabled, ok := raw["enabled"].(bool)
	p := HostPlugin{ID: str(raw["entryId"]), Name: str(raw["moduleName"]), Enabled: enabled, Issue: pluginIssue(raw["error"])}
	if bundles {
		p.ID = str(raw["name"])
		p.Name = p.ID
		p.Installed = raw["installed"] == true
		// A local tarball can replace a same-name profile dependency even
		// when that bundle is disabled or an official package is on demand.
		p.ArchiveConflict = p.Installed || raw["availability"] != "missing" || raw["official"] == true
		if version := str(raw["version"]); !privacy.UnsafeLabel(version) {
			p.Version = version
		}
		if desc := str(raw["description"]); !privacy.Sensitive(desc) {
			p.Description = desc
		}
	} else {
		switch phase := str(raw["fiberPhase"]); phase {
		case "failed", "pending", "active", "loading", "unloading":
			p.FiberPhase = phase
		}
	}
	if !ok || p.ID == "" || p.Name == "" || privacy.UnsafeLabel(p.ID) || privacy.UnsafeLabel(p.Name) {
		return HostPlugin{}, false
	}
	if raw["readOnlyReason"] != nil {
		switch reason := str(raw["readOnlyReason"]); reason {
		case "management-required", "unaddressable":
			p.ReadOnlyReason = reason
		default:
			p.ReadOnlyReason = "read-only"
		}
	} else if bundles && !enabled && !p.Installed && raw["optional"] != true {
		p.ReadOnlyReason = "not-installed"
	}
	// The Host has no revision field. Capture the immutable selection
	// attributes, including the private origin, before asking for consent.
	p.identity = pluginKey(bundles, p.ID, p.Name, p.Installed, raw["version"], raw["source"],
		raw["patchId"], raw["optional"], raw["official"], raw["availability"], raw["installTarget"])
	if p.ReadOnlyReason == "" {
		p.Revision = pluginKey(p.identity, p, raw["removable"])
	}
	return p, true
}

func (c *Client) ReadHostPlugins(ctx context.Context, bundles bool) (*HostPlugins, error) {
	method := "pluginManager/listPlugins"
	if bundles {
		method = "pluginManager/listBundles"
	}
	value, err := c.Call(ctx, method, nil)
	rows, ok := value.([]any)
	if err != nil || !ok {
		return nil, errPluginsUnavailable
	}
	catalog := &HostPlugins{Items: make([]HostPlugin, 0, len(rows))}
	seen := map[string]int{}
	for _, item := range rows {
		p, ok := hostPlugin(obj(item), bundles)
		if !ok {
			continue
		}
		if n, duplicate := seen[p.ID]; duplicate {
			catalog.Items[n].Revision, p.Revision = "", ""
			catalog.Items[n].ReadOnlyReason, p.ReadOnlyReason = "unaddressable", "unaddressable"
		}
		seen[p.ID] = len(catalog.Items)
		catalog.Items = append(catalog.Items, p)
	}
	return catalog, nil
}

func (c *Client) SetHostPlugin(ctx context.Context, bundles bool, revision string, enabled bool) (*HostPlugins, error) {
	// Bundle changes can replace Loader entries. A second confirmation
	// must not race the first write or its inventory readback.
	if !c.pluginMu.TryLock() {
		return nil, errPluginsBusy
	}
	defer c.pluginMu.Unlock()
	before, err := c.ReadHostPlugins(ctx, bundles)
	if err != nil {
		return nil, err
	}
	var selected HostPlugin
	for _, p := range before.Items {
		if p.Revision == revision {
			selected = p
			break
		}
	}
	if selected.Revision == "" || selected.Enabled == enabled {
		return nil, errPluginsStale
	}
	method, key := "pluginManager/setPluginEnabled", "id"
	if bundles {
		method, key = "pluginManager/setBundleEnabled", "name"
	}
	result, err := c.Call(ctx, method, object{key: selected.ID, "enabled": enabled})
	if err != nil {
		if denied, ok := errors.AsType[*RemoteError](err); ok {
			switch denied.Code {
			case "gateway/forbidden", "remote-access/denied", "permission/denied":
				return nil, errPluginsDenied
			}
		}
		return nil, errPluginsUnverified
	}
	receipt := obj(result)
	if receipt["stage"] != "enable" || receipt["target"] != selected.ID || receipt["enabled"] != nil && receipt["enabled"] != enabled {
		return nil, errPluginsUnverified
	}
	after, err := c.ReadHostPlugins(ctx, bundles)
	if err != nil {
		return nil, errPluginsUnverified
	}
	after.Application = str(receipt["application"])
	switch after.Application {
	case "failed", "cancelled":
		after.Issue = pluginIssue(receipt["error"])
		return after, nil
	case "restart-required":
		switch reason := str(receipt["restartReason"]); reason {
		case "no-hmr", "package-moved", "host-module", "unmanaged-plugin", "module-comparison":
			after.Issue = reason
		}
	case "overridden", "applied":
	default:
		return nil, errPluginsUnverified
	}
	// A restart or a higher-priority patch can leave the old effective
	// state visible. Never replace it with the requested state.
	for _, p := range after.Items {
		if p.identity == selected.identity && p.ReadOnlyReason != "unaddressable" && (after.Application != "applied" || p.Enabled == enabled) {
			return after, nil
		}
	}
	return nil, errPluginsUnverified
}
