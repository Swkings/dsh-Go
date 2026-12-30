package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Swkings/dsh-Go/internal/remote"
)

const companionPath = "/dsh-go/v1/companion"

func companionFailure(err error) error {
	if refusal, ok := errors.AsType[*RemoteError](err); ok {
		switch refusal.Code {
		case "companion/conflict", "companion/store-changed", "companion/forbidden",
			"companion/unavailable", "companion/not-found", "companion/corrupt-store",
			"companion/io-error", "companion/limit-reached", "companion/too-large",
			"companion/invalid-request":
			return errors.New(refusal.Code)
		}
	}
	if status, ok := errors.AsType[*HTTPError](err); ok &&
		(status.Status == http.StatusUnauthorized || status.Status == http.StatusForbidden) {
		return errors.New("companion/forbidden")
	}
	if EndpointAbsent(err, companionPath) || errors.Is(err, remote.ErrUnsupported) {
		return errors.New("companion/unavailable")
	}
	// A server error may echo the submitted memory. Keep it out of WebView errors.
	return errors.New("companion/request-failed")
}

func (c *Client) companion(ctx context.Context, method, path, storeID string, body object) (object, error) {
	var payload any
	if method == http.MethodPost {
		payload = body
	}
	value, err := c.Bridge(ctx, method, companionPath+path, payload)
	if err != nil {
		return nil, companionFailure(err)
	}
	doc := obj(value)
	if _, ok := integer(doc["revision"]); !ok || str(doc["storeId"]) == "" {
		return nil, errProtocol
	}
	if storeID != "" && doc["storeId"] != storeID {
		return nil, errors.New("companion/store-changed")
	}
	return doc, nil
}

// Only the Host applies writes. Never replay a conflict against a newer revision.
func (c *Client) Companion(ctx context.Context, operation string, body map[string]any) (map[string]any, error) {
	const invalid = "companion/invalid-request"
	switch operation {
	case "signals":
		return c.companionSignals(ctx)
	case "taskCapabilities", "tasks", "task", "taskSource", "taskArtifact", "taskWorkbook", "taskFolder", "taskInput",
		"createTask", "cancelTask", "amendTask", "taskApproval", "respondTaskApproval",
		"runTaskForeground", "stopTaskForeground":
		return c.companionTasks(ctx, operation, body)
	}
	storeID := str(body["storeId"])
	if operation != "state" && storeID == "" {
		return nil, errors.New(invalid)
	}
	switch operation {
	case "rooms", "openRoom", "createRoom":
		return c.companionRooms(ctx, operation, storeID, str(body["sessionId"]))
	case "state":
		return c.companion(ctx, http.MethodGet, "", "", nil)
	case "memories":
		return c.companion(ctx, http.MethodGet, "/memories", storeID, nil)
	case "context":
		// The context selector accepts only query and limit.
		query := object{"query": body["query"]}
		if limit, ok := body["limit"]; ok {
			query["limit"] = limit
		}
		return c.companion(ctx, http.MethodPost, "/context", storeID, query)
	case "interact":
		return c.companion(ctx, http.MethodPost, "/events", storeID, body)
	case "remember":
		return c.companion(ctx, http.MethodPost, "/memories", storeID, body)
	case "forget":
		return c.companion(ctx, http.MethodPost, "/memories/delete", storeID, body)
	case "clear":
		return c.companion(ctx, http.MethodPost, "/memories/clear", storeID, body)
	default:
		return nil, errors.New(invalid)
	}
}

func (c *Client) CompanionExport(ctx context.Context, storeID string, revision int64) ([]byte, error) {
	doc, err := c.companion(ctx, http.MethodGet, "/export", storeID, nil)
	if err != nil {
		return nil, err
	}
	if storeID == "" || doc["schema"] != "dsh-go/companion-export" || list(doc["memories"]) == nil {
		return nil, errProtocol
	}
	if current, _ := integer(doc["revision"]); current != revision {
		return nil, errors.New("companion/conflict")
	}
	return json.MarshalIndent(doc, "", "  ")
}
