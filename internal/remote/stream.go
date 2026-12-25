package remote

import (
	"context"
	"errors"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote/wire"
	"github.com/google/uuid"
)

func (s *Session) WriteFrame(ctx context.Context, frame object) error {
	id := str(frame["streamId"])
	switch frame["type"] {
	case "cancel":
		_, err := s.Call(ctx, "harness.remote.stream.close", object{"streamId": id})
		return err
	case "open":
		method := str(frame["endpoint"])
		if !streams[method] {
			return ErrUnsupported
		}
		params := object{"streamId": id, "endpoint": s.endpoint(method), "payload": frame["payload"]}
		if s.Has("harness.remote.stream.transfer.v1") {
			params["transferFrames"] = true
		}
		_, err := s.Call(ctx, "harness.remote.stream.open", params)
		if e, ok := errors.AsType[*wire.Error](err); ok && e.Remote && e.Code == "METHOD_NOT_ALLOWED" {
			return &Refused{Code: e.Code, Endpoint: method}
		}
		return err
	default:
		return errors.New("remote/no-stream-uplink")
	}
}

func (s *Session) ReadFrame(ctx context.Context) (object, error) {
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-s.Done():
			return nil, errClosed
		case event, ok := <-s.connection.Events():
			if !ok {
				return nil, errClosed
			}
			data := event.Data
			id := str(data["streamId"])
			if id == "" {
				continue
			}
			switch event.Name {
			case "harness.remote.frame":
				if data["hasValue"] != true {
					continue
				}
				if raw, exists := data["transfer"]; exists {
					if _, ambiguous := data["value"]; ambiguous || !s.Has("harness.remote.stream.transfer.v1") {
						return nil, errProtocol
					}
					return object{"type": "item", "streamId": id, "value": transferred{id, obj(raw)}}, nil
				}
				return object{"type": "item", "streamId": id, "value": data["value"]}, nil
			case "harness.remote.stream.closed":
				switch data["reason"] {
				case "failed":
					return object{"type": "error", "streamId": id, "error": data["failure"]}, nil
				case "peer-disconnected":
					s.Close()
					return nil, errClosed
				default:
					return object{"type": "end", "streamId": id}, nil
				}
			}
		}
	}
}

type transferred struct {
	stream string
	desc   object
}

// Resolve runs in the consuming subscription. A large history download must
// not hold up terminal output or approvals on another stream.
func (s *Session) Resolve(ctx context.Context, item any) (any, error) {
	pending, ok := item.(transferred)
	if !ok {
		return item, nil
	}
	id := str(pending.desc["transferId"])
	if len(id) != 36 || uuid.Validate(id) != nil {
		return nil, errProtocol
	}
	defer s.release(id)
	ctx, cancel := context.WithTimeout(ctx, 65*time.Second)
	defer cancel()
	frame, err := s.readChunks(ctx, id, pending.desc)
	if err != nil {
		return nil, err
	}
	if _, nested := frame["transfer"]; nested || frame["streamId"] != pending.stream || frame["hasValue"] != true {
		return nil, errProtocol
	}
	return frame["value"], nil
}
