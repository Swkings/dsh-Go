package dsh

import (
	"context"
	"strings"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

func mcpPublicName(name string) bool {
	return name != "" && !strings.Contains(name, "://") && !privacy.UnsafeLabel(name)
}

type MCPProbe struct {
	OK             bool     `json:"ok"`
	Stage          string   `json:"stage,omitempty"`
	DurationMS     float64  `json:"durationMs"`
	ToolNames      []string `json:"toolNames"`
	Truncated      bool     `json:"truncated"`
	CloseConfirmed bool     `json:"closeConfirmed"`
	CleanupFailed  bool     `json:"cleanupFailed"`
}

// A snapshot may contain browser authorization links and messages from a
// third-party transport. Only the manager's status fields belong in the UI.
func mcpStatuses(data any) ([]object, error) {
	rows, ok := data.([]any)
	if !ok {
		return nil, errMCPUnavailable
	}
	statuses := make([]object, 0, len(rows))
	for _, row := range rows {
		item := obj(row)
		name := str(item["name"])
		configured, known := item["configured"].(bool)
		if !known || !mcpPublicName(name) {
			continue
		}
		raw := obj(item["status"])
		state := str(raw["state"])
		switch state {
		case "closed", "waiting-credentials", "waiting-authorization", "connecting", "connected", "reconnecting", "failed", "disabled":
		default:
			state = "unknown"
		}
		status := object{"state": state}
		switch reason := str(raw["reason"]); reason {
		case "expired", "missing", "rejected", "binding", "scope", "gave-up", "reconnect-disabled", "unclosed-generation", "load", "cleanup":
			status["reason"] = reason
		}
		if n, valid := integer(raw["toolCount"]); valid {
			status["toolCount"] = n
		}
		if result := obj(raw["result"]); result != nil {
			status["result"] = object{"closeConfirmed": result["closeConfirmed"] == true, "cleanupFailed": result["cleanupError"] != nil}
		}
		statuses = append(statuses, object{"name": name, "configured": configured, "status": status})
	}
	return statuses, nil
}

func (c *Client) WatchMCP(ctx context.Context, emit func(any)) error {
	err := c.stream(ctx, "mcpManager/watch", object{}, nil, "", func(d delivery) error {
		rows, err := mcpStatuses(d.item)
		if err == nil {
			emit(rows)
		}
		return err
	})
	if err != nil && ctx.Err() == nil {
		return errMCPUnavailable
	}
	return ctx.Err()
}

func (c *Client) ProbeMCPServer(ctx context.Context, name string) (*MCPProbe, error) {
	data, err := c.Call(ctx, "mcpManager/probe", object{"name": name})
	if err != nil {
		return nil, errMCPUnavailable
	}
	return mcpProbeResult(obj(data))
}

func mcpProbeResult(row object) (*MCPProbe, error) {
	ok, known := row["ok"].(bool)
	elapsed, timed := row["durationMs"].(float64)
	closed, confirmed := row["closeConfirmed"].(bool)
	if !known || !timed || !confirmed {
		return nil, errMCPUnavailable
	}
	r := &MCPProbe{OK: ok, DurationMS: elapsed, CloseConfirmed: closed, CleanupFailed: row["cleanupError"] != nil, ToolNames: []string{}}
	if !ok {
		switch stage := str(row["stage"]); stage {
		case "connect", "list":
			r.Stage = stage
		}
		return r, nil
	}
	tools, present := row["toolNames"].([]any)
	if !present {
		return nil, errMCPUnavailable
	}
	r.Truncated = row["truncated"] == true
	for _, value := range tools {
		if tool := str(value); mcpPublicName(tool) {
			r.ToolNames = append(r.ToolNames, tool)
		}
	}
	return r, nil
}

func (c *Client) RestartMCPServer(ctx context.Context, name string) error {
	if _, err := c.Call(ctx, "mcpManager/restart", object{"name": name}); err != nil {
		return errMCPUnverified
	}
	return nil
}
