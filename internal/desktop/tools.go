package desktop

import (
	"context"
	"errors"
	"maps"
	"strings"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

// The webview can only use tool operations with a corresponding UI.
// Login, session deletion and approval replies have dedicated methods.
func (s *Service) Tool(ctx context.Context, method string, args map[string]any) (any, error) {
	switch method {
	case "deepseekChatImport/limits", "directoryPicker/list", "directoryPicker/createDirectory",
		"workspace/create", "workspace/delete", "workspace/rename",
		"workspace/pinSession", "workspace/unpinSession", "workspace/archiveSession",
		"workspaceFiles/list", "workspaceFiles/read", "fileReferences/list",
		"terminal/list", "terminal/create", "terminal/close", "terminal/rename", "terminal/environment", "terminal/shells",
		"job/kill", "schedule/catalog", "schedule/history", "schedule/run", "schedule/edit", "schedule/create", "schedule/update", "schedule/delete",
		"goals/get", "goals/create", "goals/edit", "goals/pause", "goals/resume", "goals/complete", "goals/clear",
		"skills/list", "agentPresets/list", "agentPresets/read",
		"pluginManager/listPlugins", "pluginManager/listBundles",
		"llm/listConfigurableProviders", "models/catalog",
		"session/selectModel", "permissionPresets/catalog":
	case "hostTerminal/capabilities", "hostTerminal/list", "hostTerminal/create", "hostTerminal/close", "hostTerminal/rename", "hostTerminal/environment":
		return s.hostTerminal(ctx, method, args)
	case "commands/execute":
		return s.permissionCommand(ctx, args)
	default:
		return nil, errors.New("dsh/unsupported-operation")
	}
	c, err := s.active()
	if err != nil {
		return nil, err
	}
	if scope, scoped := args["scope"]; scoped && strings.HasPrefix(method, "goals/") {
		agent, _ := args["agentId"].(string)
		var cancel context.CancelFunc
		ctx, cancel, err = s.goalContext(ctx, c, agent, scope)
		if err != nil {
			return nil, err
		}
		defer cancel()
		args = maps.Clone(args)
		delete(args, "scope")
	}
	if method == "goals/get" {
		agent, _ := args["agentId"].(string)
		return c.Goal(ctx, agent)
	}
	result, err := c.Call(ctx, method, args)
	if (method == "deepseekChatImport/limits" || method == "fileReferences/list") && dsh.EndpointAbsent(err, method) {
		return nil, nil
	}
	return result, err
}

// The task tool can select any session. The chat dock is tied to one snapshot,
// even if the next Host has an identically named session and goal.
func (s *Service) goalContext(ctx context.Context, c *dsh.Client, id string, scope any) (context.Context, context.CancelFunc, error) {
	owner, target, err := s.chatTarget(id)
	if err != nil || owner != c || target.key != scope {
		return nil, nil, errDisconnected
	}
	ctx, cancel := commandContext(ctx, target)
	return ctx, cancel, nil
}
