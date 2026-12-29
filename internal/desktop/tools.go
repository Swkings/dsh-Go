package desktop

import (
	"context"
	"errors"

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
