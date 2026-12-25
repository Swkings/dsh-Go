package remote

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote/wire"
	"github.com/google/uuid"
)

const (
	directLimit   = 2 << 20
	chunkSize     = 512 << 10
	transferLimit = 288 << 20
	transferRPC   = "harness.remote.transfer."
)

var ErrUnsupported = errors.New("METHOD_NOT_ALLOWED")

// A refusal by the remote dispatcher is distinct from a refusal returned
// inside the service response, even if both have the same code.
type Refused struct{ Code, Endpoint string }

func (e *Refused) Error() string { return e.Code }

func (s *Session) Invoke(ctx context.Context, method string, args object) (object, error) {
	if !commands[method] && !reads[method] {
		return nil, ErrUnsupported
	}
	endpoint := s.endpoint(method)
	timeout := 65 * time.Second
	switch endpoint {
	case "speech/transcribe":
		timeout = 3 * time.Minute
	case "commands/execute":
		if parts := strings.Fields(str(args["line"])); len(parts) != 0 && parts[0] == "/compact" {
			if len(parts) == 1 && s.SupportsCompaction() {
				return nil, ErrCompactionRequired
			}
			timeout = 30 * time.Minute
		}
	}
	req := object{"endpoint": endpoint, "payload": object{"args": args}}
	encoded, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	request, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	supports := s.Has("harness.remote.transfer.v1")
	if len(encoded) > directLimit || (supports && method == "dsBot/call" && args["endpoint"] == "state") {
		if endpoint == "commands/execute" {
			// The transfer commit runs the command and owns its cancellation.
			return s.transfer(request, encoded)
		}
		return s.transfer(ctx, encoded)
	}
	reply, err := s.Call(request, "harness.remote.call", req)
	if e, ok := errors.AsType[*wire.Error](err); ok && e.Remote {
		switch e.Code {
		case "RESPONSE_TOO_LARGE":
			if supports && canRepeat(endpoint, args) {
				return s.transfer(ctx, encoded)
			}
		case "METHOD_NOT_ALLOWED", "gateway/invocation-unavailable":
			return nil, &Refused{Code: e.Code, Endpoint: endpoint}
		}
	}
	return obj(reply), err
}

func (s *Session) release(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Release only a handle on the original connection. Closing a lost
	// transport also removes its outstanding transfers.
	_, _ = s.Call(ctx, transferRPC+"close", object{"transferId": id})
}

func (s *Session) transfer(ctx context.Context, encoded []byte) (object, error) {
	if !s.Has("harness.remote.transfer.v1") || len(encoded) > transferLimit {
		return nil, errors.New("FRAME_TOO_LARGE")
	}
	id, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	key := id.String()
	defer s.release(key)
	count := (len(encoded) + chunkSize - 1) / chunkSize
	if _, err := s.Call(ctx, transferRPC+"open", object{"transferId": key, "totalBytes": len(encoded), "totalChunks": count}); err != nil {
		return nil, err
	}
	for i := range count {
		start := i * chunkSize
		data := base64.StdEncoding.EncodeToString(encoded[start:min(start+chunkSize, len(encoded))])
		if _, err := s.Call(ctx, transferRPC+"chunk", object{"transferId": key, "index": i, "data": data}); err != nil {
			return nil, err
		}
	}
	value, err := s.Call(ctx, transferRPC+"commit", object{"transferId": key})
	if err != nil {
		return nil, err
	}
	desc := obj(value)
	if desc["kind"] == "inline" {
		return obj(desc["response"]), nil
	}
	if desc["transferId"] != key {
		return nil, errProtocol
	}
	return s.readChunks(ctx, key, desc)
}

func (s *Session) readChunks(ctx context.Context, id string, desc object) (object, error) {
	n, _ := desc["totalBytes"].(float64)
	total := int(n)
	chunks := (total + chunkSize - 1) / chunkSize
	if desc["kind"] != "chunked" || total < 1 || total > transferLimit || n != float64(total) || desc["totalChunks"] != float64(chunks) {
		return nil, errProtocol
	}
	buf := make([]byte, 0, min(total, chunkSize))
	for i := range chunks {
		value, err := s.Call(ctx, transferRPC+"read", object{"transferId": id, "index": i})
		if err != nil {
			return nil, err
		}
		row := obj(value)
		want := min(total-len(buf), chunkSize)
		encoded := str(row["data"])
		if row["transferId"] != id || row["index"] != float64(i) || len(encoded) != base64.StdEncoding.EncodedLen(want) {
			return nil, errProtocol
		}
		part, err := base64.StdEncoding.Strict().DecodeString(encoded)
		if err != nil || len(part) != want {
			return nil, errProtocol
		}
		buf = append(buf, part...)
	}
	var result object
	if json.Unmarshal(buf, &result) != nil || result == nil {
		return nil, errProtocol
	}
	return result, nil
}
