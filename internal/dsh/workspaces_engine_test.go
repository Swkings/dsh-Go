package dsh_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestWorkspaceSessionUpdates(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	client, err := dsh.Login(ctx, base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	other, err := dsh.Login(ctx, base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	id, err := other.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	type object = map[string]any
	frames := make(chan any, 16)
	done := make(chan error, 1)
	watch, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		done <- client.WatchWorkspaces(watch, func(frame any) { frames <- frame })
	}()
	wait := func(kind string) object {
		t.Helper()
		for {
			select {
			case next := <-frames:
				frame := next.(object)
				if frame["type"] == kind {
					return frame
				}
			case err := <-done:
				t.Fatalf("workspace stream closed before %s: %v", kind, err)
			case <-ctx.Done():
				t.Fatalf("missing %s frame", kind)
			}
		}
	}
	wait("baseline")
	for _, action := range []struct {
		method, kind string
		present      bool
	}{
		{"pinSession", "pinned", true}, {"unpinSession", "pinned", false},
		{"archiveSession", "archived", true}, {"unarchiveSession", "archived", false},
	} {
		request := object{"sessionId": id}
		if action.method == "archiveSession" {
			request["stopActivity"] = false
		}
		if _, err := other.Call(ctx, "workspace/"+action.method, object{"request": request}); err != nil {
			t.Fatal(action.method, err)
		}
		frame := wait(action.kind)
		ids, ok := frame[action.kind+"SessionIds"].([]any)
		if !ok || (action.present && (len(ids) != 1 || ids[0] != id)) || (!action.present && len(ids) != 0) {
			t.Fatal("workspace view disagrees after", action.method)
		}
	}
	stop()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
