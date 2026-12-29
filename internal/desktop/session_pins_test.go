package desktop

import (
	"context"
	"errors"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestSetSessionsPinned(t *testing.T) {
	s, _ := commandHost(t, func(_ context.Context, _ string, _ commandObject) commandObject {
		t.Error("stale or invalid requests reached the Host")
		return nil
	})
	connection, _ := s.PromptConnection()
	ctx := t.Context()
	for _, ids := range [][]string{nil, {"a", "a"}, {" "}, {"a", "\nb"}} {
		if n, err := s.SetSessionsPinned(ctx, connection, ids, true); n != 0 || !errors.Is(err, errPinSelection) {
			t.Fatal("invalid request accepted")
		}
	}
	if n, err := s.SetSessionsPinned(ctx, connection+"-stale", []string{"id"}, true); n != 0 || !errors.Is(err, errDisconnected) {
		t.Fatal("old connection accepted")
	}
	for _, name := range []string{"workspace/pinSession", "workspace/unpinSession"} {
		if _, err := s.Tool(ctx, name, nil); err == nil || err.Error() != "dsh/unsupported-operation" {
			t.Fatal("unscoped entry still allowed")
		}
	}
}

func TestSetSessionsPinnedEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	type obj = map[string]any
	frames := make(chan obj, 16)
	service := New(func(name string, data any) {
		if name == "tool:workspace" {
			select {
			case frames <- data.(obj):
			case <-ctx.Done():
			}
		}
	})
	defer service.ServiceShutdown()
	if _, err := service.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal("cannot connect to isolated engine")
	}
	connection, err := service.PromptConnection()
	if err != nil {
		t.Fatal("connection not ready")
	}
	var ids []string
	for range 3 {
		id, err := service.Create(ctx, "", "")
		if err != nil {
			t.Fatal("cannot create isolated conversation")
		}
		ids = append(ids, id)
	}
	if err := service.Subscribe("workspace", "workspace/follow", nil); err != nil {
		t.Fatal(err)
	}
	defer service.Unsubscribe("workspace")
	read := func(kind string) obj {
		t.Helper()
		for {
			select {
			case <-ctx.Done():
				t.Fatalf("missing %s frame", kind)
			case item := <-frames:
				frame, _ := item["value"].(obj)
				if frame["type"] == kind {
					return frame
				}
				if item["done"] == true {
					t.Fatal("unexpected workspace termination")
				}
			}
		}
	}
	read("baseline")
	verify := func(ids ...any) {
		t.Helper()
		got := read("pinned")["pinnedSessionIds"]
		if !reflect.DeepEqual(got, append([]any{}, ids...)) {
			t.Fatal("Host did not confirm expected pin order")
		}
	}
	apply := func(selection []string, pin bool, want int) {
		t.Helper()
		n, err := service.SetSessionsPinned(ctx, connection, selection, pin)
		if err != nil || n != want {
			t.Fatalf("expected %d confirmed changes, got %d", want, n)
		}
	}
	apply(ids[:2], true, 2)
	verify(ids[1])
	verify(ids[0], ids[1])
	apply(ids[:2], false, 2)
	verify(ids[1])
	verify()
	if _, err := service.Tool(ctx, "workspace/archiveSession", obj{"request": obj{"sessionId": ids[1], "stopActivity": false}}); err != nil {
		t.Fatal("cannot archive test fixture")
	}
	read("archived")
	apply(ids, true, 2)
	verify(ids[2])
	verify(ids[0], ids[2])
}
