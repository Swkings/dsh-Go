package dsh

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestWorkspaceFreshBaselineOnReconnect(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var opens atomic.Int32
	firstSeen := make(chan struct{})
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		serveWatch(t, ctx, w, r, "workspace/follow", func(conn *websocket.Conn, id string) {
			send := func(kind string) {
				if err := wsjson.Write(ctx, conn, object{"type": "item", "streamId": id, "value": object{"type": kind}}); err != nil {
					t.Error(err)
				}
			}
			if opens.Add(1) == 1 {
				send("baseline")
				select {
				case <-firstSeen:
				case <-ctx.Done():
				}
				return
			}
			send("archived")
			send("replace")
			send("pinned")
			var msg object
			_ = wsjson.Read(ctx, conn, &msg)
		})
	})
	watch, stop := context.WithCancel(ctx)
	defer stop()
	var frames []string
	err := c.WatchWorkspaces(watch, func(item any) {
		frames = append(frames, str(obj(item)["type"]))
		if len(frames) == 1 {
			close(firstSeen)
		}
		if frames[len(frames)-1] == "pinned" {
			stop()
		}
	})
	if !errors.Is(err, context.Canceled) || !slices.Equal(frames, []string{"baseline", "replace", "pinned"}) {
		t.Fatalf("frames %v, err %v", frames, err)
	}
}
