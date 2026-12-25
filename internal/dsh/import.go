package dsh

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"time"

	"github.com/Swkings/dsh-Go/internal/version"
)

// Import streams a ZIP with a declared length or requests the Host's account
// export. Cancellation cannot undo sessions that the Host already committed.
func (c *Client) Import(ctx context.Context, workspaceID, locale string, archive io.Reader, length int64, progress func(map[string]any)) (map[string]any, error) {
	if c.tunnel != nil {
		return nil, errors.New("session-import/remote-unsupported")
	}
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	path := "/api/deepseek-chat-import/"
	mediaType := "application/octet-stream"
	if archive == nil {
		path += "account"
		mediaType = "application/json"
		_, offset := time.Now().Zone()
		payload, err := json.Marshal(object{
			"workspaceId": workspaceID,
			"client":      object{"locale": locale, "version": version.Version, "timezoneOffsetSeconds": offset},
		})
		if err != nil {
			return nil, err
		}
		archive, length = bytes.NewReader(payload), int64(len(payload))
	} else {
		path += "archive?workspaceId=" + url.QueryEscape(workspaceID)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, archive)
	if err != nil {
		return nil, err
	}
	request.ContentLength = length
	request.Header.Set("Content-Type", mediaType)
	request.AddCookie(c.cookie)
	// Account exports can be silent for minutes. The operation owns cancellation.
	client := *c.http
	client.Timeout = 0
	res, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, &HTTPError{res.StatusCode}
	}
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if kind != "application/x-ndjson" {
		return nil, errProtocol
	}
	return importResult(res.Body, progress)
}

func importResult(body io.Reader, progress func(map[string]any)) (map[string]any, error) {
	decoder := json.NewDecoder(body)
	for {
		var line object
		err := decoder.Decode(&line)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil, errors.New("deepseekChatImport/interrupted")
			}
			return nil, err
		}
		switch line["type"] {
		case "export", "download", "progress":
			progress(line)
		case "outcome":
			outcome := obj(line["outcome"])
			if outcome["ok"] == false {
				failure := obj(outcome["error"])
				return nil, &RemoteError{Code: "deepseekChatImport/" + str(failure["reason"]), Message: str(failure["message"])}
			}
			result := obj(outcome["value"])
			ids, hasIDs := result["sessionIds"].([]any)
			skipped, hasSkipped := result["skipped"].([]any)
			_, hasOmitted := integer(result["omittedByLimit"])
			if outcome["ok"] != true || !hasIDs || !hasSkipped || !hasOmitted {
				return nil, errProtocol
			}
			for _, id := range ids {
				if _, ok := id.(string); !ok {
					return nil, errProtocol
				}
			}
			for _, skip := range skipped {
				if obj(skip) == nil {
					return nil, errProtocol
				}
			}
			return result, nil
		default:
			return nil, errProtocol
		}
	}
}
