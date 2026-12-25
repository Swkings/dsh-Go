package account

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/Swkings/dsh-Go/internal/remote/wire"
)

func (a *Account) discover(ctx context.Context, s *login, id string) (string, error) {
	var body map[string]any
	_, err := a.authorized(ctx, s, "", "GET", "/api/v1/routing/hosts/"+url.PathEscape(id), &body)
	if err != nil {
		if remote, ok := err.(*failure); ok && remote.status == 404 {
			switch remote.code {
			case "NOT_FOUND", "METHOD_NOT_FOUND", "REQUEST_FAILED", "INVALID_MESSAGE":
				return s.Server, nil
			}
		}
		return "", err
	}
	return route(s.Server, body)
}

// A legacy standard lane may omit its socket only on the account origin.
// Otherwise both endpoints must identify exactly the same canonical origin.
func route(server string, body map[string]any) (string, error) {
	lane := body["lane"]
	if lane != "standard" && lane != "pro" {
		return "", errInvalid
	}
	api, hasAPI := body["apiBaseUrl"]
	socket, hasWS := body["deviceWsUrl"]
	if id, ok := body["gatewayId"]; ok {
		text, _ := id.(string)
		if lane != "standard" || strings.TrimSpace(text) == "" {
			return "", errInvalid
		}
	} else if lane == "standard" && !hasWS && (!hasAPI || api == server) {
		return server, nil
	}
	raw, _ := api.(string)
	gateway, err := origin(raw)
	if err != nil || raw != gateway || !strings.HasPrefix(gateway, "https://") && gateway != server || socket != "ws"+strings.TrimPrefix(gateway, "http")+"/ws/v1/connect" {
		return "", errInvalid
	}
	return gateway, nil
}

func (a *Account) ice(ctx context.Context, s *login, gateway, id string) ([]wire.ICEServer, error) {
	var body struct {
		IceServers []struct {
			URLs                 json.RawMessage
			Username, Credential string
		}
	}
	if _, err := a.authorized(ctx, s, gateway, "GET", "/api/v1/turn/credentials?connection_id="+url.QueryEscape(id), &body); err != nil {
		return nil, err
	}
	var servers []wire.ICEServer
	for _, entry := range body.IceServers {
		var urls []string
		var value string
		if json.Unmarshal(entry.URLs, &urls) != nil {
			if json.Unmarshal(entry.URLs, &value) != nil || value == "" {
				continue
			}
			urls = []string{value}
		}
		if len(urls) > 0 {
			servers = append(servers, wire.ICEServer{URLs: urls, Username: entry.Username, Credential: entry.Credential})
		}
	}
	return servers, nil
}
