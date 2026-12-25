package desktop

import (
	"context"
	"errors"

	"github.com/Swkings/dsh-Go/internal/host"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func agentChallenge(ctx context.Context, ch *host.Channel, op string, args map[string]any) (map[string]any, error) {
	backend, _ := args["backend"].(string)
	id, _ := args["loginId"].(string)
	challenge, err := ch.Challenge(ctx, backend, id)
	if err != nil {
		return nil, err
	}
	if args["site"] != challenge.Site {
		return nil, errors.New("auth-flow-changed")
	}
	switch op {
	case "auth-open":
		if challenge.URL == "" || application.Get().Browser.OpenURL(challenge.URL) != nil {
			return nil, errors.New("auth-open-failed")
		}
	case "auth-copy":
		if challenge.Code == "" || !application.Get().Clipboard.SetText(challenge.Code) {
			return nil, errors.New("auth-copy-failed")
		}
	}
	return map[string]any{}, nil
}
