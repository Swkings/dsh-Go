package dsh

import (
	"context"
	"errors"
	"strings"
)

const mcpNamespace = "mcp-manager"

var (
	errMCPUnavailable = errors.New("mcp/unavailable")
	errMCPReadOnly    = errors.New("mcp/read-only")
	errMCPInvalid     = errors.New("mcp/invalid")
	errMCPConflict    = errors.New("mcp/conflict")
	errMCPRejected    = errors.New("mcp/rejected")
	errMCPUnverified  = errors.New("mcp/unverified")
)

// MCPSettings lists only plain HTTP servers owned by the profile.
// Enabled is a setting. The manager reports connection status separately.
type MCPSettings struct {
	Revision int64       `json:"revision"`
	Writable bool        `json:"writable"`
	Servers  []MCPServer `json:"servers"`
}

type MCPServer struct {
	Name    string `json:"name"`
	Origin  string `json:"origin"`
	Enabled bool   `json:"enabled"`
}

func (c *Client) MCPSettings(ctx context.Context) (*MCPSettings, error) {
	s, err := c.mcpSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	return &s.MCPSettings, nil
}

func (c *Client) CreateMCPServer(ctx context.Context, revision int64, name, address string) (*MCPSettings, error) {
	name, address = strings.TrimSpace(name), strings.TrimSpace(address)
	if !mcpValidName(name) || mcpOrigin(address) == "" {
		return nil, errMCPInvalid
	}
	s, err := c.mcpEdit(ctx, revision)
	if err != nil {
		return nil, err
	}
	key := mcpFold(name)
	for existing := range s.taken {
		if mcpFold(existing) == key {
			return nil, errMCPConflict
		}
	}
	// The manager mounts enabled servers immediately. Saving alone must
	// never contact a third party or register tools.
	entry := object{"transport": "streamable-http", "url": address, "enabled": false}
	op := object{"op": "set", "path": []string{"servers", name}, "value": entry}
	return c.mcpMutation(ctx, revision, op, name, mcpRoute{address: address})
}

func (c *Client) SetMCPServerEnabled(ctx context.Context, revision int64, name string, enabled bool) (*MCPSettings, error) {
	s, err := c.mcpEdit(ctx, revision)
	if err != nil {
		return nil, err
	}
	route, ok := s.routes[name]
	if !ok {
		return nil, errMCPConflict
	}
	if route.enabled == enabled {
		return &s.MCPSettings, nil
	}
	route.enabled = enabled
	op := object{"op": "set", "path": []string{"servers", name, "enabled"}, "value": enabled}
	return c.mcpMutation(ctx, revision, op, name, route)
}

func (c *Client) RemoveMCPServer(ctx context.Context, revision int64, name string) (*MCPSettings, error) {
	s, err := c.mcpEdit(ctx, revision)
	if err != nil {
		return nil, err
	}
	if _, ok := s.routes[name]; !ok {
		return nil, errMCPConflict
	}
	op := object{"op": "unset", "path": []string{"servers", name}}
	return c.mcpMutation(ctx, revision, op, name, mcpRoute{})
}

func (c *Client) mcpEdit(ctx context.Context, revision int64) (*mcpCatalog, error) {
	s, err := c.mcpSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	if s.Revision != revision {
		return nil, errMCPConflict
	}
	if !s.Writable {
		return nil, errMCPReadOnly
	}
	return s, nil
}

func (c *Client) mcpMutation(ctx context.Context, revision int64, op object, name string, want mcpRoute) (*MCPSettings, error) {
	const method = "settings/mutate"
	receipt, err := c.Call(ctx, method, object{"ns": mcpNamespace, "expectedRevision": revision, "ops": []object{op}})
	if err != nil {
		if EndpointAbsent(err, method) {
			return nil, errMCPUnavailable
		}
		if remote, ok := errors.AsType[*RemoteError](err); ok {
			switch remote.Code {
			case "settings/conflict":
				return nil, errMCPConflict
			case "settings/rejected", "gateway/bad-request":
				return nil, errMCPRejected
			}
		}
		return nil, errMCPUnverified
	}
	next, ok := integer(obj(receipt)["revision"])
	after, err := c.mcpSnapshot(ctx)
	if err != nil || !ok || obj(receipt)["ns"] != mcpNamespace || next <= revision || after.Revision != next {
		return nil, errMCPUnverified
	}
	if after.routes[name] != want || op["op"] == "unset" && after.taken[name] {
		return nil, errMCPUnverified
	}
	return &after.MCPSettings, nil
}
