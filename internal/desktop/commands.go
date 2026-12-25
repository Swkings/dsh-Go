package desktop

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func (s *Service) Commands(ctx context.Context, id, scope string) ([]dsh.CommandInfo, error) {
	c, target, err := s.chatTarget(id)
	if err != nil || target.key != scope {
		return nil, errDisconnected
	}
	ctx, cancel := commandContext(ctx, target)
	defer cancel()
	return commandCatalog(ctx, c, target, true)
}

func (s *Service) ExecuteCommand(ctx context.Context, id, scope, line string) (dsh.CommandResult, error) {
	c, target, err := s.chatTarget(id)
	if err != nil || target.key != scope {
		return dsh.CommandResult{}, errDisconnected
	}
	if !target.write.TryLock() {
		return dsh.CommandResult{}, errors.New("dsh/command-busy")
	}
	defer target.write.Unlock()
	ctx, cancel := commandContext(ctx, target)
	defer cancel()
	name := dsh.CommandName(line)
	if name == "" {
		return dsh.CommandResult{}, errors.New("dsh/command-unrecognized")
	}
	// Skills are prompt text. Only the live Host catalog can authorize the
	// name for dispatch. The Host still decides access and command semantics.
	host, err := commandCatalog(ctx, c, target, false)
	if err != nil {
		return dsh.CommandResult{}, err
	}
	if !slices.ContainsFunc(host, func(row dsh.CommandInfo) bool { return row.Name == name }) {
		return dsh.CommandResult{}, errors.New("dsh/command-unrecognized")
	}
	result, err := executeCommand(ctx, c, id, line)
	if target.ctx.Err() != nil {
		return dsh.CommandResult{}, errDisconnected
	}
	return result, err
}

func commandContext(ctx context.Context, target *chatScope) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(target.ctx, cancel)
	return ctx, func() { stop(); cancel() }
}

func staleCommand(ctx context.Context, target *chatScope) error {
	if target.ctx.Err() != nil {
		return errDisconnected
	}
	return ctx.Err()
}

func commandCatalog(ctx context.Context, c *dsh.Client, target *chatScope, withSkills bool) ([]dsh.CommandInfo, error) {
	if err := staleCommand(ctx, target); err != nil {
		return nil, err
	}
	host, err := c.Commands(ctx, target.id)
	if stale := staleCommand(ctx, target); stale != nil {
		return nil, stale
	}
	if err != nil {
		if err.Error() == "dsh/invalid-response" {
			return nil, err
		}
		return nil, errors.New("dsh/command-unavailable")
	}
	// The app owns these shortcuts. In particular, Host /export initiates
	// a browser download that cannot be delivered to the Wails window.
	seen := map[string]bool{"new": true, "model": true, "export": true, "terminal": true, "features": true}
	rows := make([]dsh.CommandInfo, 0, len(host))
	for _, row := range host {
		if !seen[row.Name] {
			seen[row.Name] = true
			rows = append(rows, row)
		}
	}
	if !withSkills {
		return rows, nil
	}
	raw, _ := c.Call(ctx, "skills/list", map[string]any{"request": map[string]any{"sessionId": target.id}})
	if err := staleCommand(ctx, target); err != nil {
		return nil, err
	}
	info, _ := raw.(map[string]any)
	skills, _ := info["skills"].([]any)
	for _, v := range skills {
		row, _ := v.(map[string]any)
		name, _ := row["name"].(string)
		key := strings.ToLower(name)
		if name == "" || seen[key] {
			continue
		}
		seen[key] = true
		description, _ := row["description"].(string)
		rows = append(rows, dsh.CommandInfo{Name: name, Description: description, Skill: true, TakesInput: true})
	}
	return rows, nil
}

func executeCommand(ctx context.Context, c *dsh.Client, id, line string) (dsh.CommandResult, error) {
	if err := ctx.Err(); err != nil {
		return dsh.CommandResult{}, err
	}
	result, err := c.ExecuteCommand(ctx, id, line)
	if err == nil {
		return result, nil
	}
	// An arbitrary RPC error can follow a successful handler, for example
	// when appending command/done fails. Only admission denials are definitive.
	if refusal, ok := errors.AsType[*dsh.RemoteError](err); ok &&
		(refusal.Code == "remote-access/denied" || refusal.Code == "gateway/forbidden") {
		return dsh.CommandResult{}, errors.New("dsh/command-rejected")
	}
	switch err.Error() {
	case "dsh/command-unrecognized", "dsh/command-unavailable", "dsh/compact-remote-unsupported":
		return dsh.CommandResult{}, err
	}
	// A command has no request ID for safe replay. A transport error can
	// occur after the Host recorded the run, so only report the uncertainty.
	return dsh.CommandResult{}, errors.New("dsh/command-outcome-unknown")
}

// The model settings page can switch permissions without a chat subscription.
// Preserve its response shape while limiting this exception to one preset.
func (s *Service) permissionCommand(ctx context.Context, args map[string]any) (any, error) {
	id, _ := args["agentId"].(string)
	line, _ := args["line"].(string)
	files, _ := args["submittedAttachments"].([]any)
	preset, ok := strings.CutPrefix(line, "/permission ")
	if !ok || len(args) != 3 || strings.TrimSpace(id) == "" || files == nil || len(files) != 0 ||
		preset == "" || preset != strings.TrimSpace(preset) || strings.ContainsAny(preset, "\r\n\u0085\u2028\u2029") {
		return nil, errors.New("dsh/unsupported-operation")
	}
	c, err := s.active()
	if err != nil {
		return nil, err
	}
	result, err := executeCommand(ctx, c, id, line)
	if err != nil {
		return nil, err
	}
	return map[string]any{"commandId": result.CommandID, "result": map[string]any{"kind": result.Kind, "text": result.Text}}, nil
}
