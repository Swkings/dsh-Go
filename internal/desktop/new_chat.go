package desktop

import (
	"context"
	"errors"
	"strings"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

var (
	errChatOption     = errors.New("dsh/chat-option-invalid")
	errChatCreate     = errors.New("dsh/chat-create-failed")
	errChatPermission = errors.New("dsh/chat-permission-failed")
	errChatModel      = errors.New("dsh/chat-model-failed")
)

func validChatChoice(value string) bool {
	return value != "" && value == strings.TrimSpace(value) && !strings.ContainsAny(value, "\x00\r\n\v\f\u0085\u2028\u2029")
}

func (s *Service) CreateWithPreset(ctx context.Context, connection, cwd, workspaceID, preset string) (string, error) {
	client := s.clientForConnection(connection)
	if client == nil {
		return "", errDisconnected
	}
	if workspaceID != "" && (cwd != "" || !validChatChoice(workspaceID)) {
		return "", errChatOption
	}
	if preset != "" && (!validChatChoice(preset) || dsh.InternalPreset(preset)) {
		return "", errChatOption
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	id, err := client.CreateWithPreset(ctx, cwd, workspaceID, preset)
	if s.clientForConnection(connection) != client {
		return "", errDisconnected
	}
	if errors.Is(err, dsh.ErrChatPresetUnconfirmed) {
		return "", dsh.ErrChatPresetUnconfirmed
	}
	if err != nil {
		return "", errChatCreate
	}
	return id, nil
}

// CreateNewChat alone accepts both a selected workspace and its independent
// fallback directory. Dedicated sessions keep CreateWithPreset's exact target.
func (s *Service) CreateNewChat(ctx context.Context, connection, cwd, workspaceID, preset string) (dsh.NewChatResult, error) {
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*dsh.NewChatResult, error) {
		if workspaceID != "" && !validChatChoice(workspaceID) || preset != "" && (!validChatChoice(preset) || dsh.InternalPreset(preset)) {
			return nil, errChatOption
		}
		created, err := c.CreateNewChat(ctx, cwd, workspaceID, preset, func() bool { return s.clientForConnection(connection) == c })
		if err == nil {
			return created, nil
		}
		if errors.Is(err, dsh.ErrChatPresetUnconfirmed) {
			return nil, dsh.ErrChatPresetUnconfirmed
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errChatCreate
	})
}

func (s *Service) ApplyChatOption(ctx context.Context, connection, id string, option ChatSetup) error {
	client := s.clientForConnection(connection)
	if client == nil {
		return errDisconnected
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !validChatChoice(id) || client.IsSubagent(id) || option.Preset != "" {
		return errChatOption
	}
	var failure error
	if option.Permission != "" {
		if !validChatChoice(option.Permission) || option.Provider != "" || option.Model != "" || option.ReasoningEffort != "" {
			return errChatOption
		}
		result, err := executeCommand(ctx, client, id, "/permission "+option.Permission)
		if err != nil || result.Kind != "success" {
			failure = errChatPermission
		}
	} else {
		if !validChatChoice(option.Provider) || !validChatChoice(option.Model) ||
			option.ReasoningEffort != "" && !validChatChoice(option.ReasoningEffort) {
			return errChatOption
		}
		if client.SelectModel(ctx, id, option.Provider, option.Model, option.ReasoningEffort) != nil {
			failure = errChatModel
		}
	}
	if s.clientForConnection(connection) != client {
		return errDisconnected
	}
	return failure
}
