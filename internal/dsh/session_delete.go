package dsh

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf16"
)

var (
	errDeleteID          = errors.New("dsh/invalid-session-id")
	errDeleteCheck       = errors.New("dsh/deletion-check-unavailable")
	errDeleteUnavailable = errors.New("dsh/deletion-unavailable")
)

func (c *Client) CanDelete(ctx context.Context) (bool, error) {
	if c.tunnel != nil {
		return false, nil
	}
	result, err := c.Bridge(ctx, http.MethodGet, "/dsh-go/v1/sessions/deletion", nil)
	if refusal, ok := errors.AsType[*HTTPError](err); ok {
		switch refusal.Status {
		case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
			return false, nil
		}
	}
	if remote, ok := errors.AsType[*RemoteError](err); ok && remote.Code == "route-not-found" {
		return false, nil
	}
	if err != nil {
		return false, errDeleteCheck
	}
	supported, ok := obj(result)["supported"].(bool)
	if !ok || obj(result)["version"] != float64(1) {
		return false, errDeleteCheck
	}
	return supported, nil
}

func (c *Client) Delete(ctx context.Context, id string) error {
	if id == "" || len(utf16.Encode([]rune(id))) > 256 || strings.IndexFunc(id, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
		return errDeleteID
	}
	ok, err := c.CanDelete(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return errDeleteUnavailable
	}
	result, err := c.Bridge(ctx, http.MethodPost, "/dsh-go/v1/sessions/delete", object{"sessionId": id})
	if remote, ok := errors.AsType[*RemoteError](err); ok {
		return &RemoteError{Code: remote.Code, Message: "Host refused session deletion"}
	}
	if err != nil {
		return err
	}
	if obj(result)["deleted"] != true || obj(result)["sessionId"] != id {
		return errProtocol
	}
	return nil
}

// DeleteListed returns only stable outcome codes to the drawer. A failed
// capability or inventory check precedes the POST and is not a lost receipt.
func (c *Client) DeleteListed(ctx context.Context, id string) string {
	if c.tunnel != nil {
		return "unavailable"
	}
	rows, err := c.Sessions(ctx)
	if err != nil {
		return "inventory-unavailable"
	}
	found := false
	for _, row := range rows {
		if row.SessionID != id {
			continue
		}
		if found || row.Blank || row.Origin == "subagent" || row.DeletionUnknown {
			return "inventory-changed"
		}
		if row.Running {
			return "session-active"
		}
		found = true
	}
	if !found {
		return "inventory-changed"
	}
	err = c.Delete(ctx, id)
	if err == nil {
		return "deleted"
	}
	if refusal, ok := errors.AsType[*RemoteError](err); ok {
		switch refusal.Code {
		case "session-active", "session-related", "writer-held", "not-found", "busy", "unavailable", "failed":
			return refusal.Code
		default:
			return "refused"
		}
	}
	switch {
	case errors.Is(err, errDeleteID):
		return "inventory-changed"
	case errors.Is(err, errDeleteCheck):
		return "check-unavailable"
	case errors.Is(err, errDeleteUnavailable):
		return "unavailable"
	case errors.Is(err, errProtocol):
		return "protocol-error"
	default:
		return "connection-lost"
	}
}
