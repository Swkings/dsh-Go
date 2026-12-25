package host

import (
	"context"
	"errors"
	"sync"
)

type remoteLogin struct {
	sync.Mutex
	challenge string
}

// Remote keeps the password challenge inside Go. Changing server or starting
// a different login flow invalidates the previous second factor.
func (c *Client) Remote(ctx context.Context, command map[string]any) (map[string]any, error) {
	c.remote.Lock()
	defer c.remote.Unlock()
	action, _ := command["action"].(string)
	switch action {
	case "login-2fa":
		if c.remote.challenge == "" {
			return nil, errors.New("remote-no-challenge")
		}
		command = map[string]any{"action": action, "code": command["code"], "challengeToken": c.remote.challenge}
	case "cancel-2fa":
		c.remote.challenge = ""
		command = nil
	case "set-server", "login-password", "oauth-start", "pair-start", "logout":
		c.remote.challenge = ""
	}
	state, err := c.request(ctx, "remote-account", command)
	if err != nil {
		return nil, err
	}
	if action == "providers" {
		providers, _ := state["providers"].([]any)
		for i, item := range providers {
			providers[i] = pick(item, "id", "displayName", "supportsQrLogin")
		}
		return map[string]any{"providers": providers, "supportsPairing": state["supportsPairing"]}, nil
	}
	if action == "login-password" && state["needs2fa"] == true {
		c.remote.challenge, _ = state["challengeToken"].(string)
		if c.remote.challenge == "" {
			return nil, errors.New("remote-invalid-challenge")
		}
		return map[string]any{"needs2fa": true}, nil
	}
	if state["signedIn"] == true {
		c.remote.challenge = ""
	}
	view := pick(state, "serverUrl", "signedIn", "account", "provider", "hostOnly", "status", "connectedHostIds")
	view["oauth"] = pick(state["oauth"], "providerId", "expiresAt")
	view["pairing"] = pick(state["pairing"], "status", "mobileName", "fingerprint", "expiresAt")
	if action == "oauth-start" {
		view["oauth"] = pick(state["oauth"], "providerId", "expiresAt", "loginUrl")
	}
	if action == "pair-start" {
		view["pairing"] = pick(state["pairing"], "status", "mobileName", "fingerprint", "expiresAt", "qrText")
	}
	hosts, _ := state["hosts"].([]any)
	for i, item := range hosts {
		hosts[i] = pick(item, "id", "name", "platform", "fingerprint", "harnessVersion", "online", "connected")
	}
	view["hosts"] = hosts
	return view, nil
}
