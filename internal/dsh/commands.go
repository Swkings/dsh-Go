package dsh

import (
	"context"
	"errors"
	"regexp"
	"strings"
)

type CommandInfo struct {
	Name         string `json:"name"`
	DefinitionID string `json:"definitionId"`
	Description  string `json:"description"`
	Hint         string `json:"hint"`
	TakesInput   bool   `json:"takesInput"`
	Skill        bool   `json:"skill"`
}

type CommandResult struct {
	CommandID string `json:"commandId"`
	Kind      string `json:"kind"`
	Text      string `json:"text"`
}

var (
	errCommandMissing     = errors.New("dsh/command-unrecognized")
	errCommandUnavailable = errors.New("dsh/command-unavailable")
	commandName           = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
)

func (c *Client) IsSubagent(id string) bool { return c.route(id).parent != "" }

func (c *Client) Commands(ctx context.Context, id string) ([]CommandInfo, error) {
	if id == "" || c.IsSubagent(id) {
		return nil, errCommandUnavailable
	}
	const method = "commands/list"
	value, err := c.Call(ctx, method, object{"agentId": id})
	if EndpointAbsent(err, method) {
		return nil, errCommandUnavailable
	}
	if err != nil {
		return nil, err
	}
	items, ok := value.([]any)
	if !ok {
		return nil, errProtocol
	}
	out := make([]CommandInfo, 0, len(items))
	for _, raw := range items {
		row := obj(raw)
		name := str(row["name"])
		if !commandName.MatchString(name) {
			continue
		}
		input := obj(row["input"])
		out = append(out, CommandInfo{
			Name: name, DefinitionID: str(row["definitionId"]), Description: str(row["description"]),
			Hint: str(input["hint"]), TakesInput: input != nil,
		})
	}
	return out, nil
}

// CommandName returns the exact Host token without its slash, or "" for an
// invalid line. Skill and application-specific routing happens before execution.
func CommandName(line string) string {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "/") {
		return ""
	}
	name := line[1:]
	if i := strings.IndexAny(name, " \t\r\n"); i >= 0 {
		name = name[:i]
	}
	if !commandName.MatchString(name) {
		return ""
	}
	return name
}

// Commands do not have prompt request IDs. If the response is lost, observe
// the session log instead of dispatching a second command.
func (c *Client) ExecuteCommand(ctx context.Context, id, line string) (CommandResult, error) {
	if id == "" || c.IsSubagent(id) {
		return CommandResult{}, errCommandUnavailable
	}
	line = strings.TrimSpace(line)
	if CommandName(line) == "" {
		return CommandResult{}, errCommandMissing
	}
	const method = "commands/execute"
	value, err := c.Call(ctx, method, object{"agentId": id, "line": line, "submittedAttachments": []any{}})
	if EndpointAbsent(err, method) {
		return CommandResult{}, errCommandUnavailable
	}
	if err != nil {
		return CommandResult{}, err
	}
	// Unknown names and syntax misses return ok:true with no value or log.
	if value == nil {
		return CommandResult{}, errCommandMissing
	}
	row := obj(value)
	result := obj(row["result"])
	kind := str(result["kind"])
	if kind != "success" && kind != "error" {
		return CommandResult{}, errProtocol
	}
	return CommandResult{CommandID: str(row["commandId"]), Kind: kind, Text: str(result["text"])}, nil
}
