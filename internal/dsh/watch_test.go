package dsh

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestWatchIndependentGaps(t *testing.T) {
	// Six isolated sequence gaps separated by successful updates must not
	// exhaust the consecutive-failure limit of one long-lived conversation.
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	client := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.CloseNow()
		for {
			var frame object
			if err := wsjson.Read(ctx, conn, &frame); err != nil {
				return
			}
			if frame["type"] == "cancel" {
				continue
			}
			send := func(item object) {
				if err := wsjson.Write(ctx, conn, object{"type": "item", "streamId": frame["streamId"], "value": item}); err != nil && ctx.Err() == nil {
					t.Error(err)
				}
			}
			switch frame["endpoint"] {
			case "$events":
				send(object{"type": "ready", "clientId": "c"})
			case "session/follow":
				send(object{"type": "snapshot", "cursor": 2, "records": []any{}})
				send(object{"type": "event", "event": object{"seq": 3, "type": "turn/start"}})
				send(object{"type": "event", "event": object{"seq": 5, "type": "turn/end"}})
			default:
				t.Error("unexpected mutation")
			}
		}
	})
	watch, stop := context.WithCancel(ctx)
	defer stop()
	snapshots := 0
	err := client.Watch(watch, "conversation", func(e Event) {
		if e.Type == "snapshot" {
			snapshots++
			if snapshots == 7 {
				stop()
			}
		}
	})
	if !errors.Is(err, context.Canceled) || snapshots != 7 {
		t.Fatalf("valid updates did not reset failure count, snapshots=%d err=%v", snapshots, err)
	}
}
