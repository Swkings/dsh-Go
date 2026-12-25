package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestAutoResumeDecisions(t *testing.T) {
	raw := object{
		"previousRun": "unsettled", "selectionLimit": 1.0,
		"items": []any{
			object{"sessionId": "a", "status": "awaiting-decision"},
			object{"sessionId": "b", "status": "awaiting-decision"},
			object{"sessionId": "c", "status": "resumed"},
			object{"sessionId": "d", "status": "failed", "error": "private details", "errorCode": "private error"},
			object{"sessionId": "e", "status": "queued"},
			object{"sessionId": "f", "status": "resuming"},
			object{"sessionId": "g", "status": "future"},
		},
		"earlierRuns": []any{object{"runId": "run", "startedAt": 12345.0, "items": []any{object{"sessionId": "old", "status": "resumed"}}}},
	}
	v, err := autoResumeView(raw)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), "private") || v.Items[6].Status != "unknown" {
		t.Fatal("diagnostics exposed or future status misclassified")
	}
	for _, invalid := range []AutoResumeDecision{
		{}, {Resume: []string{"a", "b"}}, {Resume: []string{"a"}, Dismiss: []string{"a"}}, {Resume: []string{"c"}},
		{Dismiss: []string{"e"}}, {Dismiss: []string{"f"}}, {Dismiss: []string{"g"}}, {Dismiss: []string{"old"}},
		{Dismiss: []string{"c", "c"}}, {Acknowledge: []string{"old"}}, {Acknowledge: []string{"run", "run"}},
	} {
		if v.Allows(invalid) {
			t.Fatalf("allowed invalid decision: %+v", invalid)
		}
	}
	if !v.Allows(AutoResumeDecision{Resume: []string{"a"}, Dismiss: []string{"b", "c", "d"}, Acknowledge: []string{"run"}}) {
		t.Fatal("valid decision rejected")
	}
	for k, value := range (object{"items": nil, "earlierRuns": []any{object{"runId": "run", "items": []any{}}}, "selectionLimit": 0.1, "previousRun": false}) {
		old := raw[k]
		raw[k] = value
		if _, err := autoResumeView(raw); !errors.Is(err, errProtocol) {
			t.Errorf("malformed %s accepted", k)
		}
		raw[k] = old
	}
}

func autoResumeWatch(t *testing.T, ctx context.Context, w http.ResponseWriter, r *http.Request, reply func(*websocket.Conn, string)) {
	t.Helper()
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		t.Error(err)
		return
	}
	defer conn.CloseNow()
	var events, open object
	if wsjson.Read(ctx, conn, &events) != nil || events["endpoint"] != "$events" ||
		wsjson.Write(ctx, conn, object{"type": "item", "streamId": events["streamId"], "value": object{"type": "ready", "clientId": "c"}}) != nil ||
		wsjson.Read(ctx, conn, &open) != nil {
		t.Error("recovery mux handshake failed")
		return
	}
	if open["endpoint"] != "sessionAutoResume/watch" || !reflect.DeepEqual(open["payload"], object{"args": object{}}) {
		t.Error("invalid watch payload")
		return
	}
	reply(conn, str(open["streamId"]))
}

func TestAutoResumeReconnect(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	var opens, writes atomic.Int32
	cancelled := make(chan bool, 1)
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/sessionAutoResume/decide" {
			writes.Add(1)
			_, args := readCall(t, r)
			want := object{"decision": object{"resume": []any{"a"}, "dismiss": []any{}, "acknowledge": []any{"earlier"}}}
			if !reflect.DeepEqual(args, want) {
				t.Error("wrong decision envelope")
			}
			// Unknown outcome: the host saw the decision but no receipt came back.
			w.WriteHeader(http.StatusOK)
			return
		}
		autoResumeWatch(t, ctx, w, r, func(conn *websocket.Conn, id string) {
			first := opens.Add(1) == 1
			view := object{"previousRun": "unsettled", "selectionLimit": 1, "items": []any{}, "earlierRuns": []any{}}
			if first {
				view["items"] = []any{object{"sessionId": "a", "status": "awaiting-decision"}}
				view["earlierRuns"] = []any{object{"runId": "earlier", "startedAt": 1, "items": []any{}}}
			}
			if err := wsjson.Write(ctx, conn, object{"type": "item", "streamId": id, "value": view}); err != nil {
				t.Error(err)
			}
			if first {
				return
			}
			var frame object
			cancelled <- wsjson.Read(ctx, conn, &frame) == nil && frame["type"] == "cancel" && frame["streamId"] == id
		})
	})
	watch, stop := context.WithCancel(ctx)
	defer stop()
	var frames []*AutoResumeView
	err := c.WatchAutoResume(watch, func(view *AutoResumeView) {
		frames = append(frames, view)
		if len(frames) == 1 {
			if err := c.DecideAutoResume(ctx, AutoResumeDecision{Resume: []string{"a"}, Acknowledge: []string{"earlier"}}); !errors.Is(err, errProtocol) {
				t.Error("malformed acknowledgement accepted")
			}
		}
		if len(frames) == 3 {
			stop()
		}
	})
	if !errors.Is(err, context.Canceled) || len(frames) != 3 || frames[0] == nil || len(frames[0].Items) != 1 || frames[1] != nil || frames[2] == nil || len(frames[2].Items) != 0 || len(frames[2].EarlierRuns) != 0 {
		t.Fatalf("old view survived carrier loss: frames=%d err=%v", len(frames), err)
	}
	select {
	case ok := <-cancelled:
		if !ok || opens.Load() != 2 || writes.Load() != 1 {
			t.Fatal("watch cancellation or command replay")
		}
	case <-ctx.Done():
		t.Fatal("missing cancel")
	}
}

func TestAutoResumeOptionalEndpoint(t *testing.T) {
	for _, test := range []struct {
		name, endpoint string
		absent         bool
	}{
		{"exact", "sessionAutoResume/watch", true}, {"other", "different/watch", false}, {"denied", "", false}, {"handshake", "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				if test.name == "handshake" {
					w.WriteHeader(404)
					return
				}
				autoResumeWatch(t, ctx, w, r, func(conn *websocket.Conn, id string) {
					code := "gateway/invocation-unavailable"
					if test.name == "denied" {
						code = "RECOVERY_DENIED"
					}
					_ = wsjson.Write(ctx, conn, object{"type": "error", "streamId": id, "error": object{"code": code, "details": object{"endpoint": test.endpoint}}})
				})
			})
			err := c.WatchAutoResume(ctx, func(*AutoResumeView) { t.Error("unexpected snapshot") })
			if (err == nil) != test.absent || ctx.Err() != nil {
				t.Fatalf("optional endpoint misclassified: %v", err)
			}
		})
	}
}
