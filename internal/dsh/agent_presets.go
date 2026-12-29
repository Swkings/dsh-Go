package dsh

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

const presetNamespace = "agent-preset-registry"
const defaultPresetKey = "selectedDefault"

type AgentPreset struct {
	Editable    bool   `json:"editable,omitempty"`
	Internal    bool   `json:"internal"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Default     bool   `json:"isDefault"`
	Broken      bool   `json:"broken"`
}

type AgentPresets struct {
	Presets  []AgentPreset `json:"presets"`
	Writable bool          `json:"writable"`
	Revision int64         `json:"revision"`
	Custom   bool          `json:"custom"`
}

func (c *Client) AgentPresets(ctx context.Context) (*AgentPresets, error) {
	catalog, _, err := c.presetCatalog(ctx)
	return catalog, err
}

// The effective default comes from the registry, including any fallback
// chosen by the Host. The settings namespace only owns the user override.
func (c *Client) presetCatalog(ctx context.Context) (*AgentPresets, object, error) {
	result, err := c.Call(ctx, "agentPresets/list", nil)
	if err != nil {
		return nil, nil, err
	}
	rows, ok := obj(result)["presets"].([]any)
	if !ok {
		return nil, nil, errProtocol
	}
	catalog := &AgentPresets{Presets: []AgentPreset{}}
	for _, raw := range rows {
		v := obj(raw)
		id := str(v["id"])
		if id == "" || privacy.UnsafeLabel(id) {
			continue
		}
		name, description := str(v["name"]), str(v["description"])
		if privacy.UnsafeLabel(name) {
			name = ""
		}
		if privacy.Sensitive(description) {
			description = ""
		}
		catalog.Presets = append(catalog.Presets, AgentPreset{
			ID: id, Name: name, Description: description, Internal: InternalPreset(id),
			Default: v["isDefault"] == true, Broken: v["broken"] != nil,
		})
	}
	c.editablePresets(ctx, catalog)
	// Older Hosts expose the catalog without editable settings.
	views, write, err := c.settingViews(ctx)
	if err != nil {
		return catalog, nil, nil
	}
	view := views[presetNamespace]
	_, node, rev := settingSchema(view, defaultPresetKey)
	if node["type"] != "string" || !editableSetting(node) {
		return catalog, nil, nil
	}
	catalog.Writable = write && view["writable"] != false
	catalog.Revision = rev
	_, catalog.Custom = obj(view["user"])[defaultPresetKey]
	return catalog, view, nil
}

func (c *Client) SetDefaultAgentPreset(ctx context.Context, revision int64, id string, reset bool) (*AgentPresets, error) {
	catalog, view, err := c.presetCatalog(ctx)
	if err != nil {
		return nil, err
	}
	if !catalog.Writable {
		return nil, errProfileReadOnly
	}
	if catalog.Revision != revision {
		return nil, errSettingConflict
	}
	op := object{"op": "unset", "path": []string{defaultPresetKey}}
	if !reset {
		refs, node, _ := settingSchema(view, defaultPresetKey)
		if InternalPreset(id) || !catalog.matches(id, false) || !refs.accepts(node, id) {
			return nil, errSettingRejected
		}
		op["op"], op["value"] = "set", id
	}
	receipt, err := c.mutateRuntime(ctx, presetNamespace, revision, []object{op})
	if err != nil {
		return nil, err
	}
	after, next, err := c.presetCatalog(ctx)
	if err != nil || next == nil || !verifiedRevision(receipt, presetNamespace, revision, after.Revision) {
		return nil, errSettingUnverified
	}
	if reset {
		if after.Custom || !after.matches("", true) {
			return nil, errSettingUnverified
		}
	} else if obj(next["user"])[defaultPresetKey] != id || !after.matches(id, true) {
		return nil, errSettingUnverified
	}
	return after, nil
}

func (a *AgentPresets) matches(id string, active bool) bool {
	for _, p := range a.Presets {
		if p.Broken || active && !p.Default {
			continue
		}
		if p.ID == id || active && id == "" {
			return true
		}
	}
	return false
}

func (c *Client) AgentPresetContent(ctx context.Context, id string) (*string, error) {
	result, err := c.Call(ctx, "agentPresets/read", object{"agentPreset": id})
	if err != nil {
		return nil, err
	}
	data := obj(result)
	content, ok := data["content"].(string)
	if !ok || data["agentPreset"] != nil && data["agentPreset"] != id {
		return nil, errProtocol
	}
	return &content, nil
}
