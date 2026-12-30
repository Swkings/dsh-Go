package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestTimelineScopeAndAdmission(t *testing.T) {
	type row = map[string]any
	for _, tc := range []struct {
		name, action, mode, want string
		lost, receiptFailed      bool
	}{
		{"idle", "control", "queue", "accepted", false, false},
		{"active", "control", "steer", "accepted", false, false},
		{"admission uncertain", "control", "queue", "unknown", true, false},
		{"receipt uncertain", "control", "queue", "receiptFailed", false, true},
		{"saved note", "annotate", "queue", "accepted", false, false},
		{"saved but not admitted", "annotate", "queue", "unknown", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New(nil)
			defer s.ServiceShutdown()
			var prompts, receipts atomic.Int32
			promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
				var rpc struct {
					RPCID   string
					Payload row
				}
				if json.NewDecoder(r.Body).Decode(&rpc) != nil {
					t.Error("invalid RPC")
					return
				}
				p := rpc.Payload
				var value row
				switch r.URL.Path {
				case "/timeline/edit":
					if p["sessionId"] != "main" {
						t.Error("wrong target")
					}
					value = row{"action": p["action"]}
					if p["action"] == "delivery" {
						receipts.Add(1)
						if tc.receiptFailed {
							w.WriteHeader(502)
							return
						}
						if p["delivery"] != tc.want {
							t.Error("wrong delivery")
						}
					} else {
						note := row{"target": p["target"], "id": p["id"], "createdAt": 42, "text": p["text"]}
						if tc.action == "control" {
							note["control"] = row{"action": "pause", "delivery": "sending"}
							value["dispatch"] = true
						}
						value["annotation"] = note
					}
				case "/api/session/prompt":
					prompts.Add(1)
					request := p["args"].(row)["request"].(row)
					if request["mode"] != tc.mode || request["sessionId"] != "main" || request["requestId"] == "" {
						t.Error("wrong admission mode")
					}
					if tc.lost {
						w.WriteHeader(502)
						return
					}
					value = row{"accepted": true}
				default:
					t.Error("unexpected request")
					return
				}
				json.NewEncoder(w).Encode(row{"type": "server-response", "rpcId": rpc.RPCID, "result": row{"ok": true, "value": value}})
			})
			ctx := t.Context()
			root, cancel := context.WithCancel(ctx)
			st := &stream{ctx: root, cancel: cancel}
			s.streams["chat"] = st
			scope := s.updateChatScope(st, "main", "snapshot")
			st.chat.running.Store(tc.mode == "steer")
			input := row{"action": tc.action, "target": row{"kind": "tree", "tree": "t"}, "intent": "pause", "text": "Hold here"}
			if _, err := s.TimelineEdit(ctx, "main", scope, row{"action": "delivery", "id": "other", "delivery": "accepted"}); !errors.Is(err, dsh.ErrTimelineEdit) {
				t.Fatal("forged receipt")
			}
			result, err := s.TimelineEdit(ctx, "main", scope, input)
			if err != nil || result == nil {
				t.Fatal("edit failed", err)
			}
			id := result.Annotation.ID
			if _, err := s.TimelineNotify(ctx, "main", scope, "other", "text"); !errors.Is(err, dsh.ErrTimelineEdit) {
				t.Fatal("wrong ID admitted")
			}
			if got, err := s.TimelineNotify(ctx, "main", scope, id, "text"); err != nil || got != tc.want {
				t.Fatal("notification", got, err)
			}
			if _, err := s.TimelineNotify(ctx, "main", scope, id, "text"); !errors.Is(err, dsh.ErrTimelineEdit) {
				t.Fatal("duplicate admitted")
			}
			if prompts.Load() != 1 || (tc.action == "control") != (receipts.Load() == 1) {
				t.Fatal("unexpected number of requests")
			}
			s.updateChatScope(st, "main", "snapshot")
			if _, err := s.TimelineEdit(ctx, "main", scope, input); !errors.Is(err, errDisconnected) {
				t.Fatal("stale view accepted")
			}
		})
	}
}

func TestTimelineProjectionEngine(t *testing.T) {
	patch, err := filepath.Abs(filepath.Join(os.Getenv("DSH_PREFIX"), "node_modules", "@deepseek-ai", "dsh-timeline", "cordis.patch.yml"))
	if err != nil {
		t.Fatal(err)
	}
	base, token := testengine.Start(t, "--patch", patch)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	events := make(chan dsh.Event, 64)
	s := New(func(name string, v any) {
		if name == "chat" {
			select {
			case events <- v.(dsh.Event):
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	if _, err = s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal(err)
	}
	id, err := s.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Watch(id, -1, watchConnection(t, s)); err != nil {
		t.Fatal(err)
	}
	scope := ""
	waitTrees := func(n int) {
		t.Helper()
		for {
			select {
			case <-ctx.Done():
				t.Fatalf("missing projection with %d trees", n)
			case e := <-events:
				if e.Type == "snapshot" {
					scope = e.Scope
				}
				if e.Type == "timeline" && e.Timeline != nil {
					if e.Scope != scope || !e.TimelineEditable || e.SessionID != id {
						t.Fatal("wrong projection owner")
					}
					if trees, ok := e.Timeline["trees"].([]any); ok && len(trees) == n {
						return
					}
				}
			}
		}
	}
	waitTrees(0)
	result, err := s.TimelineEdit(ctx, id, scope, map[string]any{"action": "import", "content": `{"format":"dsh-timeline-tree","version":1,"title":"Trip","tasks":[{"id":"a","title":"First"}]}`})
	if err != nil || result == nil || result.Tree == "" {
		t.Fatal("missing imported plan", err)
	}
	waitTrees(1)
	removed, err := s.TimelineEdit(ctx, id, scope, map[string]any{"action": "remove", "tree": result.Tree, "draft": true})
	if err != nil || removed == nil || !removed.Removed {
		t.Fatal("remove not confirmed", err)
	}
	waitTrees(0)
}
