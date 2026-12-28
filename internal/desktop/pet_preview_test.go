package desktop

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/mobile"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestPetReplyWindow(t *testing.T) {
	for _, action := range []string{"reply", "dismissPreview", "new", "disconnect"} {
		t.Run(action, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			var openedChat map[string]string
			s := New(func(name string, data any) {
				if name == "pet:open" {
					openedChat = data.(map[string]string)
				}
			})
			defer s.ServiceShutdown()
			opened := make(chan struct{})
			requests := make(chan string, 1)
			connection := promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/remote.mux" {
					var rpc struct {
						RPCID   string `json:"rpcId"`
						Method  string
						Payload struct {
							Args struct {
								Request struct{ RequestID, SessionID string }
							}
						}
					}
					if json.NewDecoder(r.Body).Decode(&rpc) != nil {
						t.Error("bad command")
						return
					}
					var value any
					switch rpc.Method {
					case "agentPresets/list":
						value = commandObject{}
					case "session/create":
						value = commandObject{"sessionId": "fresh"}
					case "session/list":
						value = commandObject{"items": []commandObject{{"sessionId": "fresh", "agentAvailable": true}}}
					case "session/prompt":
						req := rpc.Payload.Args.Request
						if req.SessionID != "fresh" || req.RequestID == "" {
							t.Error("missing request receipt")
						}
						requests <- req.RequestID
					default:
						t.Errorf("unexpected RPC: %s", rpc.Method)
						return
					}
					json.NewEncoder(w).Encode(commandObject{"type": "server-response", "rpcId": rpc.RPCID, "result": commandObject{"ok": true, "value": value}})
					return
				}
				c, err := websocket.Accept(w, r, nil)
				if err != nil {
					t.Error(err)
					return
				}
				defer c.CloseNow()
				read := func(endpoint string) any {
					var frame struct {
						Endpoint, StreamID string
						Payload            struct {
							Args struct {
								Request struct{ Address struct{ SessionID string } }
							}
						}
					}
					if wsjson.Read(ctx, c, &frame) != nil || frame.Endpoint != endpoint || endpoint == "session/follow" && frame.Payload.Args.Request.Address.SessionID != "fresh" {
						t.Error("wrong preview target")
					}
					return frame.StreamID
				}
				send := func(id any, value commandObject) {
					if wsjson.Write(ctx, c, commandObject{"type": "item", "streamId": id, "value": value}) != nil {
						t.Error("socket write")
					}
				}
				send(read("$events"), commandObject{"type": "ready", "clientId": "fixture"})
				streamID := read("session/follow")
				close(opened)
				if action == "reply" {
					var rows []commandObject
					event := func(kind string, data commandObject) {
						rows = append(rows, commandObject{"event": commandObject{"seq": len(rows) + 1, "type": kind, "data": data}})
					}
					event("turn/start", commandObject{"turn": 1})
					event("user/message", commandObject{"role": "user", "source": commandObject{"kind": "user", "rpcId": <-requests}})
					event("assistant/message", commandObject{"turn": 1, "message": commandObject{"content": []any{commandObject{"type": "text", "text": "**Land ahead** 🐋"}}}})
					event("turn/end", commandObject{"turn": 1, "reason": commandObject{"kind": "completed"}})
					send(streamID, commandObject{"type": "snapshot", "records": rows, "cursor": len(rows)})
				}
				c.Read(ctx)
			})
			do := func(action, key string) mobile.PetAskReply {
				return s.petAsk(ctx, mobile.PetAskRequest{Action: action, Offer: key, Text: "sail"})
			}
			offer := do("new", "").Offer
			sent := do("send", offer)
			key := sent.Preview
			if key == "" || key == offer || strings.Contains(key, "fresh") || sent.Reply != "" || sent.Issue != "" {
				t.Fatal("send did not return an independent receipt")
			}
			do("close", offer)
			if do("preview", offer).Issue != "stale" {
				t.Fatal("send token authorized preview")
			}
			if do("openPreview", key).Issue != "stale" {
				t.Fatal("unseen reply opened chat")
			}
			out := make(chan mobile.PetAskReply, 1)
			go func() { out <- do("preview", key) }()
			select {
			case <-opened:
			case <-ctx.Done():
				t.Fatal("no preview read")
			}
			if do("preview", key).Issue != "stale" {
				t.Fatal("duplicate wait")
			}
			if do("dismissPreview", "old").Issue != "stale" {
				t.Fatal("unrelated dismissal accepted")
			}
			switch action {
			case "dismissPreview":
				do(action, key)
			case "new":
				if do("new", "").Offer == "" {
					t.Fatal("waiting preview blocked a new panel")
				}
			case "disconnect":
				s.Disconnect()
			}
			select {
			case got := <-out:
				if action == "reply" {
					if got.Reply != "Land ahead 🐋" || got.Issue != "" {
						t.Fatal("no single-use plain text preview", got.Issue)
					}
				} else if got.Issue != "stale" || got.Reply != "" {
					t.Fatal("retired window got reply")
				}
			case <-ctx.Done():
				t.Fatal("preview remained blocked")
			}
			if do("preview", key).Issue != "stale" {
				t.Fatal("preview replayed")
			}
			if action == "reply" {
				if do("openPreview", key).Issue != "" || len(openedChat) != 2 || openedChat["connection"] != connection || openedChat["sessionID"] != "fresh" {
					t.Fatal("tap lost target or forwarded private metadata")
				}
				openedChat = nil
			}
			if do("openPreview", key).Issue != "stale" || openedChat != nil {
				t.Fatal("retired preview opened chat")
			}
		})
	}
}

func TestPetTapRetired(t *testing.T) {
	for _, action := range []string{"expired", "dismissPreview", "reconnect"} {
		t.Run(action, func(t *testing.T) {
			s := New(func(name string, _ any) {
				if name == "pet:open" {
					t.Error("tap reached another view")
				}
			})
			defer s.ServiceShutdown()
			host := func(http.ResponseWriter, *http.Request) { t.Error("unexpected RPC") }
			promptHost(t, s, host)
			p := &petPreview{key: "view", id: "original", until: time.Now().Add(time.Second)}
			s.petAsks.preview = p
			switch action {
			case "expired":
				p.until = time.Now().Add(-time.Second)
			case "dismissPreview":
				s.petAsk(t.Context(), mobile.PetAskRequest{Action: action, Offer: p.key})
			case "reconnect":
				promptHost(t, s, host)
			}
			if s.petAsk(t.Context(), mobile.PetAskRequest{Action: "openPreview", Offer: p.key}).Issue != "stale" {
				t.Fatal("retired tap")
			}
		})
	}
}
