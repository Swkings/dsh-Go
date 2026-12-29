package dsh

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Swkings/dsh-Go/internal/privacy"
	"github.com/rivo/uniseg"
)

var (
	errPresetSource  = errors.New("preset/unavailable")
	errPresetInvalid = errors.New("preset/invalid")
	errPresetStale   = errors.New("preset/stale")
	errPresetPrivate = errors.New("preset/private")
	presetID         = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	bundleName       = regexp.MustCompile(`^(@[A-Za-z0-9_-][A-Za-z0-9_.-]*/)?[A-Za-z0-9_-][A-Za-z0-9_.-]*$`)
)

const presetModule = "@deepseek-ai/dsh-agent-preset"

type PresetDraft struct {
	BaseID      string `json:"baseId"`
	Source      string `json:"source"`
	Edit        bool   `json:"edit"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Prompt      string `json:"prompt"`
	Complete    bool   `json:"complete"`
	Enabled     []bool `json:"enabled"`
}

type PresetFiles struct {
	PackageJSON string `json:"packageJSON"`
	Patch       string `json:"patch"`
	Replacing   string `json:"replacing"`
}

func customPreset(id string) bool {
	switch id {
	case "standard", "minimal", "cordis", "ptc":
		return false
	}
	return !InternalPreset(id) && presetID.MatchString(id)
}

// A bundle can only be replaced when it is the unique removable owner
// of the declaration. The client never removes or installs it directly.
func (c *Client) presetOwners(ctx context.Context) map[string]string {
	rows, err := c.Call(ctx, "pluginManager/listBundles", nil)
	if err != nil {
		return nil
	}
	owners := map[string]string{}
	for _, raw := range list(rows) {
		bundle := obj(raw)
		if bundle["removable"] != true || bundle["official"] == true || bundle["optional"] == true {
			continue
		}
		name := str(bundle["name"])
		for _, entry := range list(bundle["rows"]) {
			row := obj(entry)
			id, ok := strings.CutPrefix(str(row["rowId"]), "preset-")
			if !ok || row["moduleName"] != presetModule || !customPreset(id) {
				continue
			}
			if _, seen := owners[id]; seen || !bundleName.MatchString(name) || privacy.UnsafeLabel(name) {
				owners[id] = ""
			} else {
				owners[id] = name
			}
		}
	}
	return owners
}

func (c *Client) editablePresets(ctx context.Context, catalog *AgentPresets) {
	if !catalog.matches("cordis", false) {
		return
	}
	var owners map[string]string
	for i, preset := range catalog.Presets {
		if preset.Broken || !customPreset(preset.ID) {
			continue
		}
		if owners == nil {
			owners = c.presetOwners(ctx)
			if owners == nil {
				return
			}
		}
		catalog.Presets[i].Editable = owners[preset.ID] != ""
	}
}

type presetOrigin struct {
	text, source, replacing, order string
}

func (c *Client) presetOrigin(ctx context.Context, baseID string, edit bool, newID string) (presetOrigin, error) {
	var origin presetOrigin
	if baseID == "" || InternalPreset(baseID) || privacy.UnsafeLabel(baseID) {
		return origin, errPresetInvalid
	}
	result, err := c.Call(ctx, "agentPresets/list", nil)
	if err != nil {
		return origin, errPresetSource
	}
	var base object
	var maxOrder int64
	creator, ordered := false, false
	for _, raw := range list(obj(result)["presets"]) {
		entry := obj(raw)
		id := str(entry["id"])
		if !edit && newID != "" && id == newID {
			return origin, errPresetStale
		}
		if n, ok := integer(entry["order"]); ok && (!ordered || n > maxOrder) {
			maxOrder, ordered = n, true
		}
		if entry["broken"] != nil {
			continue
		}
		if id == "cordis" {
			creator = true
		}
		if id == baseID {
			base = entry
		}
	}
	if !creator || base == nil {
		return origin, errPresetStale
	}
	if edit {
		if privacy.UnsafeLabel(str(base["name"])) || privacy.Sensitive(str(base["description"])) {
			return origin, errPresetPrivate
		}
		if !customPreset(baseID) {
			return origin, errPresetInvalid
		}
		origin.replacing = c.presetOwners(ctx)[baseID]
		if origin.replacing == "" {
			return origin, errPresetStale
		}
		if order, ok := integer(base["order"]); ok {
			origin.order = strconv.FormatInt(order, 10)
		}
	} else {
		if !ordered {
			maxOrder = 9
		}
		origin.order = strconv.FormatInt(maxOrder+1, 10)
	}
	content, err := c.AgentPresetContent(ctx, baseID)
	if err != nil {
		return origin, errPresetSource
	}
	origin.text = *content
	data, _ := json.Marshal([]any{baseID, base["name"], base["description"], origin.text, origin.order, origin.replacing})
	sum := sha256.Sum256(data)
	origin.source = hex.EncodeToString(sum[:])
	return origin, nil
}

func (c *Client) PresetTemplate(ctx context.Context, baseID string, edit bool) (*PresetTemplate, error) {
	origin, err := c.presetOrigin(ctx, baseID, edit, "")
	if err != nil {
		return nil, err
	}
	template, _, err := composePreset(origin.text, nil)
	if err != nil {
		return nil, err
	}
	template.Source = origin.source
	return &template, nil
}

// Build again just before sending. Do not let a stale preview change
// the target bundle, substitute a new composition or reach a normal chat.
func (c *Client) BuildPresetFiles(ctx context.Context, draft PresetDraft, sessionID string) (*PresetFiles, error) {
	if !customPreset(draft.ID) || draft.Edit && draft.ID != draft.BaseID || !draft.Edit && len(draft.ID) > 40 ||
		strings.TrimSpace(draft.Name) == "" || privacy.UnsafeLabel(draft.Name) || uniseg.GraphemeClusterCount(draft.Name) > 40 ||
		uniseg.GraphemeClusterCount(draft.Description) > 120 {
		return nil, errPresetInvalid
	}
	if privacy.Sensitive(draft.Description) || privacy.Sensitive(draft.Prompt) {
		return nil, errPresetPrivate
	}
	origin, err := c.presetOrigin(ctx, draft.BaseID, draft.Edit, draft.ID)
	if err != nil {
		return nil, err
	}
	if origin.source != draft.Source {
		return nil, errPresetStale
	}
	_, plugins, err := composePreset(origin.text, &draft)
	if err != nil {
		return nil, err
	}
	if sessionID != "" {
		state, err := c.Call(ctx, "session/projections", object{"request": object{"sessionId": sessionID}})
		if err != nil || obj(obj(state)["values"])["agentPreset"] != "cordis" {
			return nil, errPresetStale
		}
	}
	return origin.files(draft, plugins)
}

func (origin presetOrigin) files(draft PresetDraft, plugins string) (*PresetFiles, error) {
	name := origin.replacing
	if name == "" {
		name = "@local/dsh-preset-" + draft.ID
	}
	pkg, _ := json.MarshalIndent(object{"name": name, "version": "1.0.0", "private": true, "type": "module", "dsh": object{"bundle": object{"patch": "./cordis.patch.yml"}}}, "", "  ")
	var patch strings.Builder
	fmt.Fprintf(&patch, "- insert:\n    - id: preset-%s\n      name: '%s'\n      config:\n        id: %s\n        name: %s\n", draft.ID, presetModule, presetQuote(draft.ID), presetQuote(draft.Name))
	if draft.Description != "" {
		fmt.Fprintf(&patch, "        description: %s\n", presetQuote(draft.Description))
	}
	if origin.order != "" {
		fmt.Fprintf(&patch, "        order: %s\n", origin.order)
	}
	patch.WriteString("        plugins:\n")
	for line := range strings.SplitSeq(strings.TrimSuffix(plugins, "\n"), "\n") {
		if line != "" {
			patch.WriteString("          ")
			patch.WriteString(line)
		}
		patch.WriteByte('\n')
	}
	if _, err := presetYAML(patch.String()); err != nil {
		return nil, err
	}
	return &PresetFiles{PackageJSON: string(pkg), Patch: patch.String(), Replacing: origin.replacing}, nil
}
