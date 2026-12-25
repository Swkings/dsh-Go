package dsh

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"time"
)

// SessionArchive streams the official session tree without decoding its logs.
// The HTTP carrier retains the authenticated mount, including an SSH forward.
func (c *Client) SessionArchive(ctx context.Context, id string, out io.Writer) error {
	if c.tunnel != nil {
		return errors.New("session-export/remote-backup-required")
	}
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	route := c.base + "/api/session.export?sessionId=" + url.QueryEscape(id) + "&includeDescendants=true"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, route, nil)
	if err != nil {
		return errors.New("session-export/invalid-request")
	}
	req.AddCookie(c.cookie)
	client := *c.http
	client.Timeout = 5 * time.Minute
	response, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("session-export/unreachable")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return &HTTPError{Status: response.StatusCode}
	}
	kind, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if kind != "application/zip" {
		return errors.New("session-export/invalid-archive")
	}
	if _, err := io.Copy(out, response.Body); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("session-export/interrupted")
	}
	return ctx.Err()
}
