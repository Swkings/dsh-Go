package desktop

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func TestDeliveryStopTiming(t *testing.T) {
	for _, scenario := range []string{"end first", "ack first", "timeout"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var turn turnSignal
				turn.Store(true)
				old := turn.done()
				done := make(chan string, 1)
				go func() {
					done <- interruptDelivery(t.Context(), old, func() error {
						if scenario == "end first" {
							turn.Store(false)
							turn.Store(true)
						}
						return nil
					})
				}()
				synctest.Wait()
				if scenario != "end first" {
					time.Sleep(9 * time.Second)
					synctest.Wait()
					if len(done) != 0 {
						t.Fatal("stop accepted but the turn is still running")
					}
					if scenario == "ack first" {
						turn.Store(false)
					} else {
						time.Sleep(time.Second)
					}
					synctest.Wait()
				}
				if len(done) == 0 || <-done != "queue" {
					t.Fatal("did not queue on the original turn end or timeout")
				}
			})
		})
	}
}

func TestDeliveryModes(t *testing.T) {
	type obj = commandObject
	for _, tc := range []struct {
		name, mode, want        string
		idle, child, failedStop bool
	}{
		{"running", "steer", "steer", false, false, false},
		{"later", "queue", "queue", false, false, false},
		{"already idle", "interrupt", "queue", true, false, false},
		{"stop", "interrupt", "queue", false, false, false},
		{"stop failed", "interrupt", "steer", false, false, true},
		{"child", "interrupt", "queue", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var running atomic.Pointer[turnSignal]
			var stopped, sent atomic.Int32
			wantStop := tc.mode == "interrupt" && !tc.idle
			ok := obj{"ok": true, "value": obj{"accepted": true}}
			s, st := commandHost(t, func(_ context.Context, method string, args obj) obj {
				if method == "session/list" {
					child := obj{
						"sessionId": "main", "origin": "subagent", "parentSessionId": "parent",
						"projections": obj{"values": obj{"subagent": obj{"mode": "continuable"}}},
					}
					return obj{"ok": true, "value": obj{"items": []obj{child}}}
				}
				request := args
				if method != "subagents/interruptByParent" {
					request = args["request"].(obj)
				}
				if tc.child {
					if request["parentSessionId"] != "parent" || request["childSessionId"] != "main" || request["mode"] != "continuable" {
						t.Error("wrong child target")
					}
				} else if request["sessionId"] != "main" {
					t.Error("wrong main session")
				}
				switch method {
				case "session/cancel", "subagents/interruptByParent":
					if (method == "session/cancel") == tc.child || !wantStop || stopped.Add(1) != 1 {
						t.Error("unexpected stop")
					}
					if tc.failedStop {
						return obj{"ok": false, "error": obj{"code": "session/agent-busy"}}
					}
					running.Load().Store(false)
					return ok
				case "session/prompt", "subagents/prompt":
					content := []any{
						obj{"type": "text", "text": "change"},
						obj{"type": "image", "mediaType": "image/png", "name": "a.png", "data": "AA=="},
					}
					field := "mode"
					if tc.child {
						field = "delivery"
					} else {
						content = append(content, obj{"type": "file", "receiptId": "staged"})
					}
					if (method == "session/prompt") == tc.child || request[field] != tc.want || request["requestId"] != "stable" ||
						!reflect.DeepEqual(request["content"], content) || (stopped.Load() == 1) != wantStop {
						t.Error("changed target, mode, request ID, ordering or attachments")
					}
					sent.Add(1)
					return ok
				default:
					t.Error("unexpected method")
					return nil
				}
			})
			running.Store(&st.chat.running)
			st.chat.running.Store(!tc.idle)
			receipts := []string{"staged"}
			if tc.child {
				if _, err := s.Sessions(t.Context()); err != nil {
					t.Fatal("could not read child route")
				}
				receipts = nil
			}
			images := []dsh.Image{{MediaType: "image/png", Name: "a.png", Data: "AA=="}}
			mode, err := s.SendDuringTurn(t.Context(), "main", st.chat.key, tc.mode, "change", "stable", images, receipts)
			if err != nil || mode != tc.want || sent.Load() != 1 {
				t.Fatal("incorrect delivery", mode, err)
			}
		})
	}
}

func TestDeliveryRetired(t *testing.T) {
	for _, action := range []string{"host", "session", "snapshot", "cancel"} {
		t.Run(action, func(t *testing.T) {
			entered := make(chan struct{})
			s, st := commandHost(t, func(ctx context.Context, method string, _ commandObject) commandObject {
				if method != "session/cancel" {
					t.Error("delivered after retiring")
					return nil
				}
				close(entered)
				if action == "snapshot" {
					return commandObject{"ok": true, "value": commandObject{"accepted": true}}
				}
				<-ctx.Done()
				return nil
			})
			st.chat.running.Store(true)
			key := st.chat.key
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := s.SendDuringTurn(ctx, "main", key, "interrupt", "change", "id", nil, nil)
				done <- err
			}()
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("missing interrupt")
			}
			if _, err := s.SendDuringTurn(ctx, "main", key, "queue", "second", "id2", nil, nil); err == nil || err.Error() != "session/inbox-busy" {
				t.Fatal("concurrent send accepted")
			}
			want := errDisconnected
			switch action {
			case "host":
				promptHost(t, s, func(http.ResponseWriter, *http.Request) { t.Error("sent to replacement host") })
			case "session":
				s.Unwatch(watchConnection(t, s))
			case "snapshot":
				s.updateChatScope(st, "main", "snapshot")
			case "cancel":
				cancel()
				want = context.Canceled
			}
			if err := <-done; !errors.Is(err, want) {
				t.Fatalf("retired send: %v", err)
			}
		})
	}
}

func TestDeliveryInvalid(t *testing.T) {
	s, st := commandHost(t, func(context.Context, string, commandObject) commandObject {
		t.Error("invalid input interrupted a real turn")
		return nil
	})
	st.chat.running.Store(true)
	scope := st.chat.key
	for _, tc := range []struct {
		key, mode, text, id, code string
		receipts                  []string
	}{
		{"old", "interrupt", "ok", "id", "dsh/disconnected", nil},
		{scope, "other", "ok", "id", "session/invalid-send-mode", nil},
		{scope, "idle", "ok", "id", "session/inbox-busy", nil},
		{scope, "interrupt", "  ", "id", "dsh/empty-prompt", nil},
		{scope, "interrupt", "ok", "", "dsh/missing-request-id", nil},
		{scope, "interrupt", "ok", "id", "dsh/file-invalid", []string{""}},
	} {
		if _, err := s.SendDuringTurn(t.Context(), "main", tc.key, tc.mode, tc.text, tc.id, nil, tc.receipts); err == nil || err.Error() != tc.code {
			t.Fatal("unexpected invalid input result", err)
		}
	}
}

func TestDeliveryNoReplay(t *testing.T) {
	var sent atomic.Int32
	s, st := commandHost(t, func(_ context.Context, method string, args commandObject) commandObject {
		if method != "session/prompt" || args["request"].(commandObject)["requestId"] != "same" {
			t.Error("changed request ID or repeated side effect")
		}
		if sent.Add(1) == 1 {
			return nil
		}
		return commandObject{"ok": false, "error": commandObject{"code": "session/agent-busy", "message": "private detail"}}
	})
	st.chat.running.Store(true)
	send := func() (string, error) {
		return s.SendDuringTurn(t.Context(), "main", st.chat.key, "steer", "hello", "same", nil, nil)
	}
	if mode, err := send(); err == nil || mode != "" || sent.Load() != 1 {
		t.Fatal("replayed or confirmed an unacknowledged prompt")
	}
	if mode, err := send(); err == nil || mode != "" || err.Error() != "session/agent-busy" || sent.Load() != 2 {
		t.Fatal("manual retry lost rejection or exposed details")
	}
}

func TestDeliveryIdle(t *testing.T) {
	type obj = commandObject
	for _, state := range []string{"idle", "queued", "unsupported", "started", "retired"} {
		t.Run(state, func(t *testing.T) {
			var sent atomic.Int32
			var onRead func()
			s, st := commandHost(t, func(_ context.Context, method string, args obj) obj {
				req := args["request"].(obj)
				if req["sessionId"] != "main" {
					t.Error("wrong session")
				}
				switch method {
				case "session/projections":
					onRead()
					next := []obj{}
					if state == "queued" {
						next = append(next, obj{"id": "new", "role": "user", "source": obj{"kind": "user"}})
					}
					values := obj{}
					if state != "unsupported" {
						values["inbox"] = obj{"next-step": []obj{}, "next-turn": next}
					}
					return obj{"ok": true, "value": obj{"values": values}}
				case "session/prompt":
					sent.Add(1)
					if req["mode"] != "queue" || req["requestId"] != "stable" {
						t.Error("sent a client-only mode or lost request id")
					}
					return obj{"ok": true, "value": obj{"accepted": true}}
				default:
					t.Error("unexpected command")
					return nil
				}
			})
			onRead = func() {
				switch state {
				case "started":
					st.chat.running.Store(true)
				case "retired":
					st.chat.cancel()
				}
			}
			mode, err := s.SendDuringTurn(t.Context(), "main", st.chat.key, "idle", "answer", "stable", nil, nil)
			if state == "idle" {
				if err != nil || mode != "queue" || sent.Load() != 1 {
					t.Fatal("idle prompt", mode, err)
				}
				return
			}
			want := "session/inbox-busy"
			if state == "retired" {
				want = "dsh/disconnected"
			}
			if err == nil || err.Error() != want || sent.Load() != 0 {
				t.Fatal("stale card", mode, err)
			}
		})
	}
}
