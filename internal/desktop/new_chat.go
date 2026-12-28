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

// A draft or settings form can outlive a connection. Pin its generation
// even when the replacement Host happens to use the same IDs.
func (s *Service) clientForConnection(connection string) *dsh.Client {
	c, generation, err := s.clientConnection()
	if err != nil || generation != connection {
		return nil
	}
	return c
}

func (s *Service) CreateWithPreset(ctx context.Context, connection, cwd, preset string) (string, error) {
	client := s.clientForConnection(connection)
	if client == nil {
		return "", errDisconnected
	}
	if preset != "" && (!validChatChoice(preset) || dsh.InternalPreset(preset)) {
		return "", errChatOption
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	id, err := client.CreateWithPreset(ctx, cwd, preset)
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
