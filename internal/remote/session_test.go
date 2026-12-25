package remote

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Swkings/dsh-Go/internal/remote/wire"
	"github.com/google/uuid"
)

type fixture struct {
	events  chan wire.Event
	done    chan struct{}
	calls   []string
	respond func(string, object) (any, error)
}

func (f *fixture) Events() <-chan wire.Event { return f.events }
func (f *fixture) Done() <-chan struct{}     { return f.done }
func (f *fixture) Transport() string         { return "relay" }
func (f *fixture) Close() error              { close(f.done); return nil }
func (f *fixture) Call(_ context.Context, method string, args object) (any, error) {
	f.calls = append(f.calls, method)
	return f.respond(method, args)
}

func setup(flags string) (*Session, *fixture) {
	f := &fixture{events: make(chan wire.Event, 4), done: make(chan struct{})}
	return &Session{connection: f, capabilities: names(flags)}, f
}

func TestNegotiation(t *testing.T) {
	for _, tc := range []struct {
		flags string
		fail  bool
	}{
		{"harness.remote.v1", true},
		{"harness.remote.v1 harness.remote.v3", true},
		{"harness.remote.v3 harness.remote.v3", true},
		{"agent.backends.v1", false},
		{"harness.remote.v3 remote.secure.16m.v1 remote.history.compact.v1", false},
	} {
		t.Run(tc.flags, func(t *testing.T) {
			_, f := setup("")
			f.respond = func(method string, args object) (any, error) {
				switch method {
				case "harness.transport.describe":
					var flags []any
					for _, cap := range strings.Fields(tc.flags) {
						flags = append(flags, cap)
					}
					return object{"capabilities": flags, "harnessVersion": "0.3.0-rc.2"}, nil
				case "remote.secure.negotiate":
					if args["maxMessageBytes"] != 16<<20 {
						t.Fatal("wrong size")
					}
					return object{"maxMessageBytes": float64(16 << 20)}, nil
				case "remote.history.configure":
					if args["compact"] != false {
						t.Fatal("history would lose tool rows")
					}
					return args, nil
				}
				t.Fatal("unexpected negotiation step", method)
				return nil, nil
			}
			s, err := Open(t.Context(), wire.Config{}, f)
			if (err != nil) != tc.fail {
				t.Fatal("handshake", err)
			}
			if err != nil {
				select {
				case <-f.done:
				default:
					t.Fatal("rejected session left open")
				}
			} else if s.HasDSH != (strings.HasPrefix(tc.flags, "harness.remote.v3")) || s.HasDSH && len(f.calls) != 3 {
				t.Fatal("invalid negotiated state")
			}
		})
	}
}

func TestEndpointCompatibility(t *testing.T) {
	// Compare with the shipped Dart carrier so an added mutation can never
	// silently inherit read replay semantics during the migration.
	b, err := os.ReadFile("../../packages/dsh_remote/lib/src/carrier/remote_endpoints.dart")
	if err != nil {
		t.Fatal(err)
	}
	for name, set := range map[string]map[string]bool{"_streamEndpoints": streams, "_replayableReads": reads, "_botReads": botReads, "harnessRemoteAllowlist": commands} {
		_, block, ok := strings.Cut(string(b), "const "+name+" = <String>{")
		if !ok {
			t.Fatal(name)
		}
		block, _, _ = strings.Cut(block, "};")
		want := map[string]bool{}
		for line := range strings.Lines(block) {
			item := strings.TrimSpace(strings.SplitN(line, "//", 2)[0])
			if item == "" || strings.HasPrefix(item, "...") {
				continue
			}
			item = strings.TrimSuffix(item, ",")
			aliases := map[string]string{"agentBackendsImageEndpoint": "agentBackends/image", "agentBackendsWatchEndpoint": "agentBackends/watch", "agentBackendsCallEndpoint": "agentBackends/call", "DsBotRpcTransport.callEndpoint": "dsBot/call", "DsBotRpcTransport.feedEndpoint": "dsBot/feed"}
			if endpoint, ok := aliases[item]; ok {
				item = endpoint
			}
			want[strings.Trim(strings.TrimPrefix(item, "r'"), "'")] = true
		}
		if !maps.Equal(want, set) {
			for k := range want {
				if !set[k] {
					t.Error(name, "missing", k)
				}
			}
			for k := range set {
				if !want[k] {
					t.Error(name, "unexpected", k)
				}
			}
		}
	}
	s, _ := setup("")
	if s.endpoint("models/catalog") != "session/modelCatalog" || s.endpoint("officeKit/generation") != "officeToPdf/generation" {
		t.Fatal("older host routing")
	}
	s.version = "0.2.3-alpha.4"
	if s.endpoint("models/catalog") != "models/catalog" || s.endpoint("officeKit/render") != "officeKit/render" {
		t.Fatal("modern host routing")
	}
}

func TestResponseTooLargeReplay(t *testing.T) {
	for _, tc := range []struct {
		method         string
		args           object
		remote, replay bool
	}{
		{"session/prompt", nil, true, false},
		{"commands/execute", object{"line": "/compact"}, true, false},
		{"workspace/delete", nil, true, false},
		{"agentBackends/call", object{"request": object{"op": "list"}}, true, false},
		{"session/list", nil, false, false},
		{"dsBot/call", object{"endpoint": "memory-view", "payload": object{"regenerate": true}}, true, false},
		{"dsBot/call", object{"endpoint": "memory-view"}, true, true},
		{"session/list", nil, true, true},
	} {
		t.Run(tc.method, func(t *testing.T) {
			s, f := setup("harness.remote.transfer.v1")
			e := &wire.Error{Remote: tc.remote, Code: "RESPONSE_TOO_LARGE"}
			f.respond = func(method string, args object) (any, error) {
				if method == "harness.remote.call" {
					return nil, e
				}
				if method == transferRPC+"commit" {
					return object{"kind": "inline", "response": object{"ok": true}}, nil
				}
				return nil, nil
			}
			result, err := s.Invoke(t.Context(), tc.method, tc.args)
			if !tc.replay {
				if err != e || len(f.calls) != 1 {
					t.Fatal("replayed an unsafe operation", f.calls, err)
				}
				return
			}
			if err != nil || result["ok"] != true || !slices.Equal(f.calls, []string{"harness.remote.call", transferRPC + "open", transferRPC + "chunk", transferRPC + "commit", transferRPC + "close"}) {
				t.Fatal(f.calls, err)
			}
		})
	}
}

func TestChunkRoundTrip(t *testing.T) {
	s, f := setup("harness.remote.transfer.v1")
	payload := strings.Repeat("行", directLimit/3+1)
	var upload []byte
	var id string
	f.respond = func(method string, args object) (any, error) {
		if method == transferRPC+"open" {
			id = str(args["transferId"])
			if uuid.MustParse(id).Version() != 7 || args["totalChunks"] != 5 {
				t.Fatal("transfer open")
			}
		}
		if id != args["transferId"] {
			t.Fatal("wrong transfer handle")
		}
		switch method {
		case transferRPC + "chunk":
			part, err := base64.StdEncoding.DecodeString(str(args["data"]))
			if err != nil || len(part) > chunkSize || args["index"] != len(upload)/chunkSize {
				t.Fatal("invalid upload", err)
			}
			upload = append(upload, part...)
		case transferRPC + "commit":
			var req object
			if json.Unmarshal(upload, &req) != nil || req["endpoint"] != "session/prompt" || obj(obj(req["payload"])["args"])["text"] != payload {
				t.Fatal("corrupt upload")
			}
			upload, _ = json.Marshal(object{"ok": true, "value": payload})
			return descriptor(id, len(upload)), nil
		case transferRPC + "read":
			index := args["index"].(int)
			offset := index * chunkSize
			return part(id, index, upload[offset:min(offset+chunkSize, len(upload))]), nil
		case transferRPC + "open", transferRPC + "close":
		default:
			t.Fatal("unexpected direct dispatch")
		}
		return nil, nil
	}
	out, err := s.Invoke(t.Context(), "session/prompt", object{"text": payload})
	if err != nil || out["value"] != payload || f.calls[len(f.calls)-1] != transferRPC+"close" {
		t.Fatal("transfer failed", err)
	}
}

func descriptor(id string, size int) object {
	return object{"kind": "chunked", "transferId": id, "totalBytes": float64(size), "totalChunks": float64((size + chunkSize - 1) / chunkSize)}
}

func part(id string, index int, data []byte) object {
	return object{"transferId": id, "index": float64(index), "data": base64.StdEncoding.EncodeToString(data)}
}

func TestStreamOrderingAndRelease(t *testing.T) {
	for _, mode := range []string{"correct", "other-stream", "wrong-index", "malformed"} {
		t.Run(mode, func(t *testing.T) {
			s, f := setup("harness.remote.stream.transfer.v1")
			id := uuid.NewString()
			stream := "chat"
			if mode == "other-stream" {
				stream = "other"
			}
			raw, _ := json.Marshal(object{"streamId": stream, "value": "data", "hasValue": true})
			desc := descriptor(id, len(raw))
			if mode == "malformed" {
				desc["totalBytes"] = float64(transferLimit + 1)
			}
			f.respond = func(method string, args object) (any, error) {
				if args["transferId"] != id {
					t.Fatal("wrong transfer")
				}
				if method == transferRPC+"read" {
					if mode == "wrong-index" {
						return part(id, 1, raw), nil
					}
					return part(id, 0, raw), nil
				}
				return nil, nil
			}
			f.events <- wire.Event{Name: "harness.remote.frame", Data: object{"streamId": "chat", "hasValue": true, "transfer": desc}}
			f.events <- wire.Event{Name: "harness.remote.stream.closed", Data: object{"streamId": "chat", "reason": "completed"}}
			frame, err := s.ReadFrame(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if len(f.calls) != 0 {
				t.Fatal("blocked the shared stream reader on a transfer")
			}
			value, err := s.Resolve(t.Context(), frame["value"])
			if mode == "correct" {
				if err != nil || value != "data" {
					t.Fatal("item missing", err)
				}
			} else if !errors.Is(err, errProtocol) {
				t.Fatal("accepted invalid stream", err)
			}
			if f.calls[len(f.calls)-1] != transferRPC+"close" {
				t.Fatal("host transfer slot leaked")
			}
			if frame, err = s.ReadFrame(t.Context()); err != nil || frame["type"] != "end" {
				t.Fatal("lost end", err)
			}
		})
	}
}
