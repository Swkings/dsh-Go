package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote"
)

const (
	rawFilePath      = "/api/session/uploadFileBinary"
	inlineFileMethod = "fileUploads/upload"
	maxInlineFile    = 30 << 20
	maxPromptFile    = 200 << 20
)

var (
	errFileInvalid     = errors.New("dsh/file-invalid")
	errFileUnsupported = errors.New("dsh/file-unsupported")
	errFileTooLarge    = errors.New("dsh/file-too-large")
	errFileRejected    = errors.New("dsh/file-rejected")
	errFileUnknown     = errors.New("dsh/file-unknown")
)

// StagePromptFile returns a receipt scoped to the host's live session. It must
// never publish to the workspace or retry a write with an uncertain outcome.
func (c *Client) StagePromptFile(ctx context.Context, id, name string, data io.ReadSeeker) (string, error) {
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if c.route(id).parent != "" {
		return "", errFileUnsupported
	}
	if data == nil || id == "" || strings.TrimSpace(name) == "" || strings.ContainsAny(name, "/\\\x00") {
		return "", errFileInvalid
	}
	size, err := data.Seek(0, io.SeekEnd)
	if err != nil || size < 0 {
		return "", errFileInvalid
	}
	if size > maxPromptFile {
		return "", errFileTooLarge
	}
	m, _, missing := c.attachmentProtocol()
	if c.tunnel == nil && !missing {
		if _, err := data.Seek(0, io.SeekStart); err != nil {
			return "", errFileInvalid
		}
		value, err := c.stageRawFile(ctx, id, name, data, size)
		if status, ok := errors.AsType[*HTTPError](err); !ok || status.Status != http.StatusNotFound {
			return fileReceipt(ctx, value, err)
		}
		c.mu.Lock()
		if m != nil && c.mux == m {
			m.noRawUpload = true
		}
		c.mu.Unlock()
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if size > maxInlineFile {
		return "", errFileTooLarge
	}
	if _, err := data.Seek(0, io.SeekStart); err != nil {
		return "", errFileInvalid
	}
	b := make([]byte, size)
	if _, err := io.ReadFull(data, b); err != nil {
		return "", errFileInvalid
	}
	// The HTTP and Remote encoders both marshal []byte as standard base64.
	// Avoid retaining another full encoded string while assembling the RPC.
	value, err := c.Call(ctx, inlineFileMethod, object{"agentId": id, "request": object{"data": b, "name": name}})
	return fileReceipt(ctx, value, err)
}

// A server can reply 404 before net/http has finished writing. Detach the
// borrowed reader before a fallback seeks on it or its owner closes the file.
type promptFileBody struct {
	mu     sync.Mutex
	source io.Reader
}

func (b *promptFileBody) Read(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.source.Read(p)
}

func (b *promptFileBody) Close() error {
	b.mu.Lock()
	b.source = http.NoBody
	b.mu.Unlock()
	return nil
}

func (c *Client) stageRawFile(ctx context.Context, id, name string, body io.Reader, size int64) (any, error) {
	query := url.Values{"sessionId": {id}, "name": {name}}
	source := &promptFileBody{source: io.LimitReader(body, size)}
	defer source.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+rawFilePath+"?"+query.Encode(), source)
	if err != nil {
		return nil, err
	}
	if size == 0 {
		req.Body = http.NoBody
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/octet-stream")
	req.AddCookie(c.cookie)
	client := *c.http
	client.Timeout = 10 * time.Minute
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, &HTTPError{res.StatusCode}
	}
	const limit = 64 << 10
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	var result object
	if err != nil || len(b) > limit || json.Unmarshal(b, &result) != nil {
		return nil, errProtocol
	}
	switch result["ok"] {
	case true:
		return result["value"], nil
	case false:
		return nil, remoteError(result["error"])
	default:
		return nil, errProtocol
	}
}

// Never surface a request URL (file name and session), raw Host diagnostic,
// or malformed receipt from this boundary.
func fileReceipt(ctx context.Context, value any, err error) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err == nil {
		if receipt := str(obj(value)["receiptId"]); strings.TrimSpace(receipt) != "" {
			return receipt, nil
		}
		return "", errFileUnknown
	}
	if errors.Is(err, remote.ErrUnsupported) || EndpointAbsent(err, inlineFileMethod) {
		return "", errFileUnsupported
	}
	if status, ok := errors.AsType[*HTTPError](err); ok {
		if status.Status == http.StatusRequestEntityTooLarge {
			return "", errFileTooLarge
		}
		if status.Status >= 400 && status.Status < 500 {
			return "", errFileRejected
		}
	}
	if failure, ok := errors.AsType[*RemoteError](err); ok {
		if failure.Code == "subagent/attachment-invalid" {
			return "", errFileUnsupported
		}
		return "", errFileRejected
	}
	if err.Error() == "FRAME_TOO_LARGE" {
		return "", errFileTooLarge
	}
	return "", errFileUnknown
}
