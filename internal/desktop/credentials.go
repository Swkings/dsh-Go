package desktop

import (
	"context"
	"errors"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

const deepSeekRef = "DEEPSEEK_API_KEY"

type Credential struct {
	Configured bool `json:"configured"`
	Writable   bool `json:"writable"`
}

func (s *Service) Credential(ctx context.Context, action, value string) (Credential, error) {
	c, err := s.active()
	if err != nil {
		return Credential{}, err
	}
	switch action {
	case "":
	case "set", "unset":
		args := map[string]any{"ref": deepSeekRef}
		if action == "set" {
			if value == "" {
				return Credential{}, errors.New("credential/empty")
			}
			args["value"] = value
		}
		if _, err = c.Call(ctx, "credentials/"+action, args); err != nil {
			// Keep untrusted responses away from the credential input.
			if remote, ok := errors.AsType[*dsh.RemoteError](err); ok {
				return Credential{}, errors.New(remote.Code)
			}
			return Credential{}, err
		}
	default:
		return Credential{}, errors.New("credential/unknown-action")
	}
	result, err := c.Call(ctx, "credentials/describe", map[string]any{"refs": []string{deepSeekRef}})
	if err != nil {
		return Credential{}, err
	}
	rows, _ := result.(map[string]any)
	entry, _ := rows[deepSeekRef].(map[string]any)
	configured, ok := entry["configured"].(bool)
	writable, known := entry["writable"].(bool)
	if !ok || !known {
		return Credential{}, errors.New("credential/invalid-response")
	}
	return Credential{configured, writable}, nil
}
