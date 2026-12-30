package dsh

import (
	"cmp"
	"context"
	"errors"
	"strings"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

type NewChatResult struct {
	SessionID         string `json:"sessionId"`
	WorkspaceFallback bool   `json:"workspaceFallback,omitempty"`
	MissingPreset     string `json:"missingPreset,omitempty"`
	UsedPreset        string `json:"usedPreset,omitempty"`
	UsedPresetName    string `json:"usedPresetName,omitempty"`
}

// Only a correlated refusal can authorize a creation fallback or a prompt
// failure alert. Keep the original error without retaining arbitrary details.
func callRejection(method string, args, result object) error {
	err := remoteError(result["error"])
	rejection, ok := err.(*RemoteError)
	if !ok || result["value"] != nil {
		return err
	}
	details := obj(obj(result["error"])["details"])
	request := obj(args["request"])
	if method == "session/prompt" {
		rejection.promptRefused = refusedPrompt(rejection.Code, request, details)
		return err
	}
	if method != "session/create" || details["sessionId"] != nil {
		return err
	}
	switch rejection.Code {
	case "workspace/not-found":
		id := str(request["workspaceId"])
		rejection.createRefused = id != "" && (details["workspaceId"] == nil || details["workspaceId"] == id)
	case "agent-preset/not-found":
		rejection.missingPreset = cmp.Or(str(details["agentPreset"]), str(request["agentPreset"]))
		rejection.createRefused = true
	case "agent-preset/no-default":
		rejection.createRefused = true
	}
	return err
}

func replacementPreset(catalog any) (string, string) {
	var first object
	for _, raw := range list(obj(catalog)["presets"]) {
		item := obj(raw)
		id := str(item["id"])
		if id == "" || id != strings.TrimSpace(id) || InternalPreset(id) || privacy.UnsafeLabel(id) || item["broken"] != nil {
			continue
		}
		if first == nil {
			first = item
		}
		if item["isDefault"] == true {
			first = item
			break
		}
	}
	name := str(first["name"])
	if privacy.UnsafeLabel(name) {
		name = ""
	}
	return str(first["id"]), name
}

// Each refusal can change one argument once. In particular, if the Host
// rejects both targets, never submit an already rejected workspace again.
func (c *Client) CreateNewChat(ctx context.Context, cwd, workspaceID, preset string, current func() bool) (*NewChatResult, error) {
	if InternalPreset(preset) {
		return nil, errChatOptionInvalid
	}
	if preset == "" {
		var err error
		preset, err = c.chatDefault(ctx)
		if err != nil {
			return nil, err
		}
	}
	created := &NewChatResult{}
	for {
		if ctx.Err() != nil || !current() {
			return nil, errDisconnected
		}
		dir := cwd
		if workspaceID != "" {
			dir = ""
		}
		id, err := c.createSession(ctx, dir, workspaceID, preset)
		if err == nil {
			created.SessionID = id
			return created, nil
		}
		rejected, ok := errors.AsType[*RemoteError](err)
		if !ok || !rejected.createRefused {
			return nil, err
		}
		if rejected.Code == "workspace/not-found" {
			workspaceID = ""
			created.WorkspaceFallback = true
			continue
		}
		if created.UsedPreset != "" || ctx.Err() != nil || !current() {
			return nil, err
		}
		catalog, readErr := c.Call(ctx, "agentPresets/list", nil)
		if readErr != nil {
			return nil, readErr
		}
		used, name := replacementPreset(catalog)
		if used == "" || used == preset || used == rejected.missingPreset {
			return nil, err
		}
		created.UsedPreset, created.UsedPresetName = used, name
		if !privacy.UnsafeLabel(rejected.missingPreset) && !InternalPreset(rejected.missingPreset) {
			created.MissingPreset = rejected.missingPreset
		}
		preset = used
	}
}
