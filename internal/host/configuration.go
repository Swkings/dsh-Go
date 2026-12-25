package host

import (
	"context"
	"errors"
	"maps"
	"net/url"
)

type fields = map[string]any

func views(data any, project func(fields) fields) []any {
	rows, _ := data.([]any)
	out := make([]any, 0, len(rows))
	for _, raw := range rows {
		if row, ok := raw.(fields); ok {
			out = append(out, project(row))
		}
	}
	return out
}

func channelView(row fields) fields {
	view := pick(row, "id", "name", "models", "fits", "uses", "transport", "authHeader", "hasKey", "piProvider", "modelSlots", "fallbackIds")
	view["endpoints"] = pick(row["endpoints"], "anthropic", "responses", "openai", "gemini")
	view["privateSettings"] = row["headers"] != nil || row["extraEnv"] != nil
	return view
}

// The Host replaces an entire channel on save. Keep unedited fields in Go so
// private headers and environment variables never round-trip through the UI.
func (ch *Channel) channelEdit(ctx context.Context, args fields) (fields, error) {
	edit := pick(args, "channelId", "name", "models", "key", "endpoints", "transport", "authHeader",
		"piProvider", "modelSlots", "fallbackIds")
	id, _ := args["channelId"].(string)
	if id == "" {
		return edit, nil
	}
	result, err := ch.request(ctx, "channels", nil)
	if err != nil {
		return nil, err
	}
	rows, _ := result["channels"].([]any)
	for _, raw := range rows {
		row, _ := raw.(fields)
		if row["id"] != id {
			continue
		}
		current := pick(row, "name", "models", "endpoints", "note", "transport", "authHeader",
			"piProvider", "modelSlots", "fallbackIds", "headers", "extraEnv")
		before, _ := current["endpoints"].(fields)
		if next, ok := edit["endpoints"].(fields); ok && !maps.Equal(before, next) {
			// Never send existing secrets to a new destination.
			if row["headers"] != nil || row["extraEnv"] != nil {
				return nil, errors.New("channel-private-endpoints")
			}
			if edit["key"] == nil {
				return nil, errors.New("channel-key-required")
			}
		}
		maps.Copy(current, edit)
		return current, nil
	}
	return nil, errors.New("unknown-channel")
}

func (ch *Channel) configure(ctx context.Context, op string, args fields) (fields, error) {
	if !ch.local {
		return nil, errors.New("gateway/unsupported-operation")
	}
	switch op {
	case "channel-save":
		edit, err := ch.channelEdit(ctx, args)
		if err != nil {
			return nil, err
		}
		args = edit
	case "channel-models", "channel-test":
		// A saved key can only be used with its saved endpoints. Even the
		// connectivity check only lists models and never triggers inference.
		args = fields{"channelId": args["channelId"], "probe": "models"}
	}
	result, err := ch.request(ctx, op, args)
	if err != nil {
		return nil, err
	}
	switch op {
	case "auth":
		return loginView(result), nil
	case "custom-agents", "custom-agent-add":
		// Existing command arguments can include credentials.
		custom := func(row fields) fields { return pick(row, "id", "label", "command") }
		if op == "custom-agent-add" {
			return custom(result), nil
		}
		return fields{"agents": views(result["agents"], custom)}, nil
	case "api-keys", "api-key-save", "api-key-use", "api-key-remove":
		view := pick(result, "backend", "active")
		view["keys"] = views(result["keys"], func(row fields) fields {
			return pick(row, "id", "name", "baseUrl", "model", "api")
		})
		return view, nil
	case "channels", "channel-use":
		view := pick(result, "hotSwitched", "restartRequired", "closedLive")
		view["targets"] = views(result["targets"], func(row fields) fields {
			return pick(row, "backend", "label", "installed", "mode", "active", "oauth", "gatewayActive", "liveCount")
		})
		view["channels"] = views(result["channels"], channelView)
		return view, nil
	case "channel-save":
		row, _ := result["channel"].(fields)
		return fields{"channel": channelView(row)}, nil
	case "channel-models", "channel-test":
		return pick(result, "ok", "models", "status", "latencyMs", "modelCount"), nil
	default:
		return fields{}, nil
	}
}

func loginView(result fields) fields {
	view := pick(result, "backend", "method", "auth", "loginId", "state", "input", "provider")
	view["providers"] = views(result["providers"], func(row fields) fields {
		item := pick(row, "id", "name", "state", "via")
		item["oauth"], item["apiKey"] = row["signIn"] != nil, row["apiKey"] != nil
		return item
	})
	if prompt, ok := result["prompt"].(fields); ok {
		view["prompt"] = fields{"type": prompt["type"], "options": views(prompt["options"], func(option fields) fields {
			return pick(option, "id", "label")
		})}
	}
	challenge := loginChallenge(result)
	view["site"], view["hasCode"] = challenge.Site, challenge.Code != ""
	return view
}

type LoginChallenge struct {
	Site string
	URL  string `json:"-"`
	Code string `json:"-"`
}

func loginChallenge(result fields) LoginChallenge {
	var challenge LoginChallenge
	if result["state"] != "waiting" {
		return challenge
	}
	if raw, ok := result["url"].(string); ok {
		if u, err := url.Parse(raw); err == nil && u.Scheme == "https" && u.User == nil && u.Hostname() != "" {
			challenge.Site, challenge.URL = u.Host, raw
		}
	}
	challenge.Code, _ = result["code"].(string)
	return challenge
}

// Re-read the active challenge on explicit user action. Neither the browser
// target nor the device code is accepted from or returned to the webview.
func (ch *Channel) Challenge(ctx context.Context, backend, loginID string) (LoginChallenge, error) {
	if !ch.local || backend == "" || loginID == "" {
		return LoginChallenge{}, errors.New("auth-flow-not-found")
	}
	result, err := ch.request(ctx, "auth", fields{"action": "status", "backend": backend, "loginId": loginID})
	if err != nil {
		return LoginChallenge{}, err
	}
	if result["loginId"] != loginID || result["backend"] != backend || result["state"] != "waiting" {
		return LoginChallenge{}, errors.New("auth-flow-not-found")
	}
	return loginChallenge(result), nil
}
