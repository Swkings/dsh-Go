package desktop

import (
	"context"
	"errors"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

// Host terminals and session terminals have separate pools. In particular,
// never turn a directory from a local Agent into input on a different Host.
func (s *Service) hostTerminal(ctx context.Context, method string, args map[string]any) (any, error) {
	connection, _ := args["connection"].(string)
	return connectedCall(ctx, s, connection, func(c *dsh.Client) (*any, error) {
		if method == "terminal/capabilities" {
			var result any = map[string]bool{"ptyUnsupported": c.SessionPTYUnsupported(ctx)}
			return &result, ctx.Err()
		}
		s.mu.Lock()
		local := s.client == c && s.draftScope.owner == "local"
		s.mu.Unlock()
		available := (args["localOnly"] != true || local) && c.HostTerminalAvailable(ctx)
		if method == "hostTerminal/capabilities" {
			var result any = map[string]bool{"hostTerminal": available}
			return &result, nil
		}
		if !available {
			return nil, errors.New("terminal/unavailable")
		}
		// Only the default shell is offered. Never accept shellPath, initialInput
		// or a caller-selected attachment through the generic Tool route.
		body := map[string]any{}
		switch method {
		case "hostTerminal/create":
			req, _ := args["request"].(map[string]any)
			launch := map[string]any{"id": req["id"], "cols": req["cols"], "rows": req["rows"]}
			if cwd, ok := req["cwd"]; ok {
				if !local {
					return nil, errors.New("terminal/unavailable")
				}
				launch["cwd"] = cwd
			}
			body["request"] = launch
		case "hostTerminal/close":
			body["id"] = args["id"]
		case "hostTerminal/rename":
			body["id"], body["title"] = args["id"], args["title"]
		}
		result, err := c.Call(ctx, method, body)
		return &result, err
	})
}
