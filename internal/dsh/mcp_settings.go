package dsh

import (
	"context"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

var mcpName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

func mcpValidName(name string) bool {
	return name != "__proto__" && mcpName.MatchString(name) && providerLabel(name)
}

// The original editor treats these variants as the same credential namespace.
func mcpFold(name string) string {
	return strings.ReplaceAll(strings.ToLower(name), "_", "-")
}

// The manager expands credential templates in URLs as well as headers.
// Keep the path private even for routes without explicit authentication.
func mcpOrigin(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		strings.ContainsAny(address, "?#\\") || strings.IndexFunc(address, unicode.IsSpace) >= 0 ||
		strings.Contains(u.Path, "${") || !providerLabel(address) || !providerLabel(u.Path) {
		return ""
	}
	if port := u.Port(); port != "" {
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return ""
		}
	}
	return u.Scheme + "://" + u.Host
}

type mcpRoute struct {
	address string
	enabled bool
}

// The resolved layer fills in ServerEntrySchema defaults. Explicit transport
// options, credentials and unrecognized fields belong to the full editor.
func plainMCPRoute(entry object) (mcpRoute, bool) {
	route := mcpRoute{address: str(entry["url"]), enabled: true}
	if entry["transport"] != "streamable-http" || route.address == "" {
		return mcpRoute{}, false
	}
	for field, value := range entry {
		switch field {
		case "transport", "url":
		case "enabled":
			enabled, ok := value.(bool)
			if !ok {
				return mcpRoute{}, false
			}
			route.enabled = enabled
		case "command", "cwd":
			if value != "" {
				return mcpRoute{}, false
			}
		case "headers", "env":
			if obj(value) == nil || len(obj(value)) != 0 {
				return mcpRoute{}, false
			}
		case "args":
			if list(value) == nil || len(list(value)) != 0 {
				return mcpRoute{}, false
			}
		case "startupTimeoutMs":
			if value != float64(30000) {
				return mcpRoute{}, false
			}
		case "toolLoading":
			if value != "eager" {
				return mcpRoute{}, false
			}
		case "reconnect":
			// Flutter writes the default even when the user changed no options.
			if policy := obj(value); len(policy) != 1 || policy["enabled"] != true {
				return mcpRoute{}, false
			}
		default:
			return mcpRoute{}, false
		}
	}
	return route, true
}

type mcpCatalog struct {
	MCPSettings
	// Only creation folds names. Removal must verify the exact key even
	// when another layer already holds a differently spelled alias.
	taken  map[string]bool
	routes map[string]mcpRoute
}

func (c *Client) mcpSnapshot(ctx context.Context) (*mcpCatalog, error) {
	views, writable, err := c.settingViews(ctx)
	view := views[mcpNamespace]
	revision, ok := integer(view["revision"])
	current := obj(obj(view["value"])["servers"])
	if err != nil || !ok || revision < 0 || revision > 1<<53-1 || current == nil {
		return nil, errMCPUnavailable
	}
	for _, key := range []string{"base", "user"} {
		layer := obj(view[key])
		if servers, set := layer["servers"]; layer == nil || set && obj(servers) == nil {
			return nil, errMCPUnavailable
		}
	}
	base := obj(obj(view["base"])["servers"])
	user := obj(obj(view["user"])["servers"])
	s := &mcpCatalog{
		MCPSettings: MCPSettings{Revision: revision, Writable: writable && view["writable"] != false, Servers: []MCPServer{}},
		taken:       map[string]bool{},
		routes:      map[string]mcpRoute{},
	}
	for _, layer := range []object{current, base, user} {
		for name := range layer {
			s.taken[name] = true
		}
	}
	protected := map[string]bool{}
	for _, secret := range list(view["secrets"]) {
		path := list(obj(secret)["path"])
		if len(path) < 2 || path[0] != "servers" || str(path[1]) == "" {
			return nil, errMCPUnavailable
		}
		name := str(path[1])
		s.taken[name] = true
		protected[name] = true
	}
	for _, name := range slices.Sorted(maps.Keys(user)) {
		if _, inherited := base[name]; inherited || protected[name] || !mcpValidName(name) {
			continue
		}
		route, own := plainMCPRoute(obj(user[name]))
		active, resolved := plainMCPRoute(obj(current[name]))
		if !own || !resolved || route != active {
			continue
		}
		origin := mcpOrigin(route.address)
		if origin == "" {
			continue
		}
		s.routes[name] = route
		s.Servers = append(s.Servers, MCPServer{Name: name, Origin: origin, Enabled: route.enabled})
	}
	return s, nil
}
