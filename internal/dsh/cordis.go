package dsh

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

var (
	errCordisUnsupported = errors.New("cordis/unsupported")
	errCordisUnavailable = errors.New("cordis/unavailable")
	errCordisStale       = errors.New("cordis/stale")
	errCordisUnverified  = errors.New("cordis/unverified")
)

// Only source-free metadata can cross into the panel. Failure messages,
// stacks, approval handles and plugin code stay outside the WebView.
type CordisPlugin struct {
	PluginID string `json:"pluginId"`
	AgentID  string `json:"agentId"`
	Revision string `json:"revision"`
	Name     string `json:"name"`
	Purpose  string `json:"purpose"`
	Versions int    `json:"versions"`
	Host     bool   `json:"host"`
	Client   bool   `json:"client"`
	Running  bool   `json:"running"`
	Status   string `json:"status"`
	Failure  string `json:"failure,omitempty"`
}

type CordisPanel struct {
	partial bool
	Plugins []CordisPlugin `json:"plugins"`
	Outcome string         `json:"outcome,omitempty"`
}

// Direct HTTP (including the owner's SSH connection) reaches these RPCs.
// A paired gateway may forward HTTP but grants no owner-only plugin channel.
func (c *Client) canManageCordis() bool {
	return c.tunnel == nil && !c.paired && c.http != nil && c.cookie != nil
}

func cordisRow(raw object) (CordisPlugin, bool) {
	id, agent := str(raw["pluginId"]), str(raw["agentId"])
	if id == "" || agent == "" || privacy.UnsafeLabel(id) || privacy.UnsafeLabel(agent) {
		return CordisPlugin{}, false
	}
	current, next := str(raw["currentPackageId"]), str(raw["nextPackageId"])
	var shown, pending, previous object
	var versions []string
	for _, item := range list(raw["packages"]) {
		pkg := obj(item)
		key := str(pkg["packageId"])
		if key == "" {
			continue
		}
		versions = append(versions, key)
		shown = pkg
		switch key {
		case next:
			pending = pkg
		case current:
			previous = pkg
		}
	}
	if pending != nil {
		shown = pending
	} else if previous != nil {
		shown = previous
	}
	active, latest := obj(raw["activeRun"]), obj(raw["latestRun"])
	p := CordisPlugin{
		PluginID: id, AgentID: agent, Versions: len(versions),
		Name: strings.TrimSpace(str(shown["name"])), Purpose: strings.TrimSpace(str(shown["purpose"])),
		Host: shown["hasHostHalf"] == true, Client: shown["hasClientHalf"] == true,
		Running: str(active["pluginRunId"]) != "", Status: "idle",
	}
	if raw["activeRun"] != nil && !p.Running {
		return CordisPlugin{}, false
	}
	if p.Name == "" || privacy.UnsafeLabel(p.Name) {
		p.Name = id
	}
	if privacy.Sensitive(p.Purpose) {
		p.Purpose = ""
	}
	if str(latest["pluginRunId"]) == "" || str(latest["packageId"]) == "" {
		latest = nil
	}
	switch {
	case latest["status"] == "awaiting-approval":
		p.Status = "awaiting-approval"
	case latest["status"] == "failed" && latest["packageId"] == shown["packageId"]:
		p.Status = "failed"
		switch phase := str(obj(latest["error"])["phase"]); phase {
		case "approval", "host-load", "host-apply", "client-load", "client-apply", "client-render":
			p.Failure = phase
		}
	case p.Running:
		p.Status = "running"
	case latest["status"] == "starting-host":
		p.Status = "starting"
	}
	// Panel RPCs accept only owner and plugin ID. Bind the user's choice
	// to the complete immutable version list and the actual activation.
	if len(versions) == len(list(raw["packages"])) && len(versions) > 0 {
		key, _ := json.Marshal([]any{
			p, versions, current, next,
			str(active["pluginRunId"]), str(active["packageId"]),
			str(latest["pluginRunId"]), str(latest["packageId"]),
		})
		p.Revision = fmt.Sprintf("%x", sha256.Sum256(key))
	}
	return p, true
}

func cordisFailure(err, fallback error) error {
	if problem, ok := errors.AsType[*RemoteError](err); ok {
		switch problem.Code {
		case "session/not-found":
			return errors.New("cordis/no-session")
		case "gateway/forbidden", "remote-access/denied", "permission/denied":
			return errors.New("cordis/denied")
		case "gateway/unknown-endpoint", "gateway/lookup-not-found", "gateway/invocation-unavailable":
			return errCordisUnsupported
		}
	}
	return fallback
}

func (c *Client) CordisInventory(ctx context.Context) (*CordisPanel, error) {
	if !c.canManageCordis() {
		return nil, errCordisUnsupported
	}
	raw, err := c.Call(ctx, "dynamicCordisRunner/inventory", nil)
	if err != nil {
		return nil, cordisFailure(err, errCordisUnavailable)
	}
	rows, ok := raw.([]any)
	if !ok {
		return nil, errCordisUnavailable
	}
	panel := &CordisPanel{Plugins: []CordisPlugin{}}
	seen := map[string]bool{}
	for _, item := range rows {
		p, ok := cordisRow(obj(item))
		if !ok {
			panel.partial = true
			continue
		}
		if seen[p.PluginID] {
			return nil, errCordisUnavailable
		}
		seen[p.PluginID] = true
		panel.Plugins = append(panel.Plugins, p)
	}
	return panel, nil
}

func (c *Client) StopCordisPlugin(ctx context.Context, revision string) (*CordisPanel, error) {
	return c.changeCordis(ctx, revision, false)
}

func (c *Client) RemoveCordisPlugin(ctx context.Context, revision string) (*CordisPanel, error) {
	return c.changeCordis(ctx, revision, true)
}

func (c *Client) changeCordis(ctx context.Context, revision string, remove bool) (*CordisPanel, error) {
	before, err := c.CordisInventory(ctx)
	if err != nil {
		return nil, err
	}
	var target CordisPlugin
	for _, p := range before.Plugins {
		if p.Revision == revision {
			target = p
			break
		}
	}
	if target.Revision == "" || !remove && !target.Running {
		return nil, errCordisStale
	}
	method, outcome := "dynamicCordisRunner/stopFromPanel", "stopped"
	if remove {
		method, outcome = "dynamicCordisRunner/undefineFromPanel", "removed"
	}
	result, err := c.Call(ctx, method, object{"agentId": target.AgentID, "pluginId": target.PluginID})
	if err != nil {
		return nil, cordisFailure(err, errCordisUnverified)
	}
	receipt := obj(result)
	switch {
	case receipt["ok"] == true:
	case receipt["ok"] == false && receipt["reason"] == "plugin-missing":
		outcome = "missing"
	case !remove && receipt["ok"] == false && receipt["reason"] == "not-running":
		outcome = "not-running"
	default:
		return nil, errCordisUnverified
	}
	after, err := c.CordisInventory(ctx)
	if err != nil {
		return nil, errCordisUnverified
	}
	wantAbsent := remove || outcome == "missing"
	for _, p := range after.Plugins {
		if p.PluginID != target.PluginID {
			continue
		}
		if wantAbsent || p.AgentID != target.AgentID || p.Running || p.Status == "awaiting-approval" || p.Status == "starting" {
			return nil, errCordisUnverified
		}
		after.Outcome = outcome
		return after, nil
	}
	if !wantAbsent || after.partial {
		return nil, errCordisUnverified
	}
	after.Outcome = outcome
	return after, nil
}
