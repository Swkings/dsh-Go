// Workspace upload protocol adapted from packages/dsh_remote/lib/src/carrier/tunnel_carrier.dart.
// SPDX-FileCopyrightText: 2026 DSH Remote contributors
// SPDX-License-Identifier: MIT
package remote

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/Swkings/dsh-Go/internal/remote/transfer"
	"github.com/Swkings/dsh-Go/internal/remote/wire"
	"github.com/google/uuid"
)

const (
	WorkspaceUpload = "workspace.upload.v1"
	maxUploadBytes  = 1 << 30
	maxUploadChunk  = 64 << 10
)

var (
	ErrUploadUnsupported = errors.New("WORKSPACE_UPLOAD_UNSUPPORTED")
	ErrUploadRead        = errors.New("UPLOAD_READ_FAILED")
	ErrUploadUnknown     = errors.New("UPLOAD_COMMIT_UNKNOWN")
	reservedUploadName   = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[1-9]|lpt[1-9])(?:\.|$)`)
	invalidUploadChars   = regexp.MustCompile(`[\x00-\x1F\x7F/\\<>:"|?*]`)
)

type UploadedFile struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

func uploadName(name string, limit int) bool {
	return name != "" && len(name) <= limit && utf8.ValidString(name) && !reservedUploadName.MatchString(name) &&
		!invalidUploadChars.MatchString(name) && !strings.HasSuffix(name, ".") && !strings.HasSuffix(name, " ") && !strings.HasPrefix(name, ".dsh-upload-")
}

func uploadCall(ctx context.Context, link transfer.Link, method string, params object) (object, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !link.Live() {
		return nil, errClosed
	}
	call, cancel := context.WithTimeout(ctx, 65*time.Second)
	defer cancel()
	result, err := link.Call(call, "workspace.upload."+method, params)
	if err != nil {
		if e, ok := errors.AsType[*wire.Error](err); ok && e.Remote {
			return nil, e
		}
		if method == "commit" {
			return nil, ErrUploadUnknown
		}
		return nil, err
	}
	if !link.Live() || ctx.Err() != nil {
		if method == "commit" {
			return nil, ErrUploadUnknown
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errClosed
	}
	return obj(result), nil
}

// UploadWorkspace uses a single negotiated session, including for cleanup.
// No mutation may be repeated, even if its response was lost.
func UploadWorkspace(ctx context.Context, link transfer.Link, sessionID, name string, size int64, source io.Reader, progress func(sent int64, committing bool)) (*UploadedFile, error) {
	if !link.Live() || !link.Has(WorkspaceUpload) {
		return nil, ErrUploadUnsupported
	}
	if sessionID == "" || len(utf16.Encode([]rune(sessionID))) > 512 || size < 0 {
		return nil, errProtocol
	}
	if !uploadName(name, 220) {
		return nil, errors.New("UPLOAD_INVALID_NAME")
	}
	if size > maxUploadBytes {
		return nil, errors.New("WORKSPACE_UPLOAD_TOO_LARGE")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	uid := id.String()
	scope := object{"uploadId": uid, "sessionId": sessionID}
	committed := false
	defer func() {
		if !committed {
			// Even a lost open acknowledgement may have allocated a handle. Abort
			// on the original link without delaying or replacing the user's error.
			go func() {
				release, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_, _ = link.Call(release, "workspace.upload.abort", scope)
			}()
		}
	}()
	opened, err := uploadCall(ctx, link, "open", object{"sessionId": sessionID, "uploadId": uid, "name": name, "totalBytes": size})
	if err != nil {
		return nil, err
	}
	count, _ := opened["chunkBytes"].(float64)
	if opened["uploadId"] != uid || count < 1 || count > maxUploadChunk || count != float64(int(count)) {
		return nil, errProtocol
	}
	// The Host may enforce a smaller path limit. Read only after admission.
	buf := make([]byte, int(count))
	for offset := int64(0); offset < size; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !link.Live() {
			return nil, errClosed
		}
		part := buf[:min(int64(len(buf)), size-offset)]
		if _, err := io.ReadFull(source, part); err != nil {
			return nil, ErrUploadRead
		}
		ack, err := uploadCall(ctx, link, "chunk", object{"sessionId": sessionID, "uploadId": uid, "offset": offset, "data": base64.StdEncoding.EncodeToString(part)})
		if err != nil {
			return nil, err
		}
		offset += int64(len(part))
		if ack["uploadId"] != uid || ack["receivedBytes"] != float64(offset) {
			return nil, errProtocol
		}
		if progress != nil {
			progress(offset, false)
		}
	}
	if progress != nil {
		progress(size, true)
	}
	result, err := uploadCall(ctx, link, "commit", scope)
	if err != nil {
		return nil, err
	}
	final := str(result["name"])
	// The Host can append the collision suffix " (9999)" at publication.
	if !uploadName(final, 227) || result["path"] != "./"+final || result["bytes"] != float64(size) {
		return nil, ErrUploadUnknown
	}
	committed = true
	return &UploadedFile{Name: final, Path: "./" + final, Bytes: size}, nil
}
