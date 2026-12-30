// Package transfer implements DSH Remote's v1 session.transfer RPCs on one
// authenticated connection. The gzip payload is opaque to the client.
package transfer

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote/wire"
)

const (
	CanExport   = "session.transfer.export.v1"
	CanImport   = "session.transfer.import.v1"
	maxSnapshot = 8 << 20
	maxChunk    = 256 << 10
)

var (
	ErrDisconnected = errors.New("backup/disconnected")
	ErrUnsupported  = errors.New("backup/unsupported")
	ErrInvalid      = errors.New("backup/invalid-response")
	ErrIntegrity    = errors.New("backup/integrity")
	ErrTooLarge     = errors.New("backup/too-large")
	ErrUnknown      = errors.New("backup/unknown")
)

type RPC interface {
	Call(context.Context, string, map[string]any) (any, error)
	Has(string) bool
	Done() <-chan struct{}
}

type Link struct {
	RPC
	Peer
}

func (l Link) Live() bool {
	if l.RPC == nil {
		return false
	}
	select {
	case <-l.Done():
		return false
	default:
		return true
	}
}

func (l Link) require(capability string) error {
	if !l.Live() {
		return ErrDisconnected
	}
	if !l.Has(capability) {
		return ErrUnsupported
	}
	return nil
}

type object = map[string]any

func (l Link) call(ctx context.Context, method string, params object) (object, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !l.Live() {
		return nil, ErrDisconnected
	}
	// The Remote client sets this deadline per RPC, not per workspace.
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	v, err := l.Call(ctx, "session.transfer."+method, params)
	if err != nil {
		return nil, err
	}
	obj, ok := v.(object)
	if !ok {
		return nil, ErrInvalid
	}
	return obj, nil
}

func (l Link) discard(method, handle string) error {
	// Cancellation still releases a read/upload handle on the original link.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := l.Call(ctx, "session.transfer."+method, object{"handle": handle})
	return err
}

func number(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		return int64(n), float64(int64(n)) == n
	case json.Number:
		value, err := n.Int64()
		return value, err == nil
	}
	return 0, false
}

func stringField(o object, key string) string { v, _ := o[key].(string); return v }

type entry struct {
	session string
	seq     int64
}
type payload struct {
	data   []byte
	digest string
}

func (p payload) verify(total int64) error {
	if total > maxSnapshot || len(p.data) > maxSnapshot {
		return ErrTooLarge
	}
	sum := sha256.Sum256(p.data)
	if total < 1 || int64(len(p.data)) != total || hex.EncodeToString(sum[:]) != p.digest {
		return ErrIntegrity
	}
	return nil
}

func (l Link) export(ctx context.Context, scope object, save func(entry, payload) error) (closeFailed bool, err error) {
	if err = l.require(CanExport); err != nil {
		return
	}
	opened, err := l.call(ctx, "export.open", object{"scope": scope})
	if err != nil {
		return
	}
	h := stringField(opened, "handle")
	if h == "" {
		return false, ErrInvalid
	}
	defer func() { closeFailed = l.discard("export.close", h) != nil }()
	size, _ := number(opened["chunkBytes"])
	sessions, ok := opened["sessions"].([]any)
	if !ok || len(sessions) > 2048 || size < 1 || size > maxChunk {
		return false, ErrInvalid
	}
	entries := make([]entry, 0, len(sessions))
	for _, item := range sessions {
		obj, _ := item.(object)
		id := stringField(obj, "sessionId")
		seq, valid := number(obj["throughSeq"])
		if id == "" || !valid || seq < -1 {
			return false, ErrInvalid
		}
		entries = append(entries, entry{id, seq})
	}
	for _, e := range entries {
		p, readErr := l.read(ctx, h, e.session, int(size))
		if readErr != nil {
			return false, readErr
		}
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if !l.Live() {
			return false, ErrDisconnected
		}
		if err = save(e, p); err != nil {
			return
		}
	}
	return
}

func (l Link) read(ctx context.Context, handle, session string, size int) (payload, error) {
	var p payload
	for {
		chunk, err := l.call(ctx, "export.read", object{"handle": handle, "sessionId": session, "offset": len(p.data)})
		if err != nil {
			return p, err
		}
		pos, valid := number(chunk["offset"])
		encoded, ok := chunk["data"].(string)
		if !valid || pos != int64(len(p.data)) || !ok || len(encoded) > base64.StdEncoding.EncodedLen(size) {
			return p, ErrInvalid
		}
		decoded, err := base64.StdEncoding.Strict().DecodeString(encoded)
		if err != nil || len(decoded) > size || base64.StdEncoding.EncodeToString(decoded) != encoded {
			return p, ErrInvalid
		}
		if len(p.data)+len(decoded) > maxSnapshot {
			return p, ErrTooLarge
		}
		p.data = append(p.data, decoded...)
		_, hasSize := chunk["totalBytes"]
		_, hasDigest := chunk["sha256"]
		if hasSize || hasDigest {
			total, ok := number(chunk["totalBytes"])
			digest, valid := chunk["sha256"].(string)
			if !ok || !valid {
				return p, ErrInvalid
			}
			p.digest = digest
			return p, p.verify(total)
		}
		if len(decoded) == 0 {
			return p, ErrInvalid
		}
	}
}

type result struct {
	session  string
	attached bool
}

func importResult(o object) (result, error) {
	id := stringField(o, "sessionId")
	attached, ok := o["workspaceAttached"].(bool)
	if id == "" || !ok {
		return result{}, ErrInvalid
	}
	return result{id, attached}, nil
}

func (l Link) upload(ctx context.Context, backup Backup, p payload, pending Restore, beforeCommit func() error) (result, error) {
	if err := l.require(CanImport); err != nil {
		return result{}, err
	}
	if err := p.verify(backup.TotalBytes); err != nil {
		return result{}, err
	}
	opened, err := l.call(ctx, "import.open", object{
		"workspaceId": pending.WorkspaceID, "batchId": pending.BatchID, "sourceSessionId": backup.SessionID, "formatVersion": 1,
	})
	if err != nil {
		return result{}, err
	}
	h := stringField(opened, "handle")
	if h == "" {
		return result{}, ErrInvalid
	}
	committing := false
	defer func() {
		if !committing {
			_ = l.discard("import.abort", h)
		}
	}()
	chunk, _ := number(opened["chunkBytes"])
	limit, _ := number(opened["maxBytes"])
	if chunk < 1 || chunk > maxChunk || limit < 1 || limit > maxSnapshot {
		return result{}, ErrInvalid
	}
	if backup.TotalBytes > limit {
		return result{}, ErrTooLarge
	}
	for offset := 0; offset < len(p.data); {
		end := min(offset+int(chunk), len(p.data))
		ack, err := l.call(ctx, "import.chunk", object{"handle": h, "offset": offset,
			"data": base64.StdEncoding.EncodeToString(p.data[offset:end])})
		if err != nil {
			return result{}, err
		}
		received, _ := number(ack["receivedBytes"])
		if received != int64(end) {
			return result{}, ErrInvalid
		}
		offset = end
	}
	if err = ctx.Err(); err != nil {
		return result{}, err
	}
	if err = beforeCommit(); err != nil {
		return result{}, err
	}
	if err = ctx.Err(); err != nil {
		return result{}, err
	}
	if !l.Live() {
		return result{}, ErrDisconnected
	}
	// The page can close before it receives the committing event. Once
	// started, wait for this receipt under the original link's RPC timeout.
	committing = true
	out, err := l.call(context.WithoutCancel(ctx), "import.commit", object{
		"handle": h, "requestId": pending.RequestID, "totalBytes": backup.TotalBytes, "sha256": p.digest,
	})
	if err != nil {
		var remote *wire.Error
		if errors.As(err, &remote) && remote.Remote && remote.Code != "TRANSPORT_CLOSED" && remote.Code != "CLIENT_CLOSED" {
			return result{}, err
		}
		return result{}, ErrUnknown
	}
	r, err := importResult(out)
	if err != nil {
		return result{}, ErrUnknown
	}
	return r, nil
}

func (l Link) check(ctx context.Context, p Restore) (result, error) {
	if err := l.require(CanImport); err != nil {
		return result{}, err
	}
	out, err := l.call(ctx, "import.status", object{"batchId": p.BatchID, "requestId": p.RequestID})
	if err != nil {
		return result{}, err
	}
	switch out["status"] {
	case "unknown":
		return result{}, ErrUnknown
	case "completed":
		return importResult(out)
	default:
		return result{}, ErrInvalid
	}
}
