package desktop

import (
	"context"
	"errors"
	"net/url"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestGoalDockScope(t *testing.T) {
	type obj = map[string]any
	var calls atomic.Int32
	ref := obj{"id": "goal", "revision": float64(2)}
	s, st := commandHost(t, func(_ context.Context, method string, args obj) obj {
		calls.Add(1)
		switch method {
		case "goals/get":
			if !reflect.DeepEqual(args, obj{"agentId": "main"}) {
				t.Error("wrong read target")
			}
		case "goals/pause":
			if !reflect.DeepEqual(args, obj{"agentId": "main", "ref": ref}) {
				t.Error("unexpected scope or target sent to Host")
			}
		default:
			t.Error("unexpected goal write")
		}
		return obj{"ok": true, "value": obj{"id": "goal", "revision": 3, "objective": "work", "phase": "paused"}}
	})
	read := obj{"agentId": "main", "scope": st.chat.key}
	pause := obj{"agentId": "main", "scope": st.chat.key, "ref": ref}
	for _, test := range []struct {
		method string
		args   obj
	}{{"goals/get", read}, {"goals/pause", pause}} {
		if _, err := s.Tool(t.Context(), test.method, test.args); err != nil {
			t.Fatal("current chat rejected")
		}
	}
	s.updateChatScope(st, "main", "snapshot")
	for _, stale := range []obj{read, pause, {"agentId": "main", "scope": nil}, {"agentId": "other", "scope": st.chat.key}} {
		for _, verb := range []string{"get", "pause", "resume", "edit", "clear"} {
			if _, err := s.Tool(t.Context(), "goals/"+verb, stale); !errors.Is(err, errDisconnected) {
				t.Fatal("stale scope accepted", verb)
			}
		}
	}
	if calls.Load() != 2 {
		t.Fatal("stale operation reached Host")
	}
}

func TestGoalDockEngine(t *testing.T) {
	type obj = map[string]any
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	scopes := make(chan string, 2)
	events := make(chan obj, 16)
	s := New(func(name string, value any) {
		switch name {
		case "chat":
			if event := value.(dsh.Event); event.Type == "snapshot" {
				select {
				case scopes <- event.Scope:
				case <-ctx.Done():
				}
			}
		case "tool:goal":
			select {
			case events <- value.(obj):
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal("isolated Host unavailable")
	}
	id, err := s.Create(ctx, t.TempDir(), "")
	if err != nil || s.Watch(id, -1, watchConnection(t, s)) != nil {
		t.Fatal("cannot watch session")
	}
	var scope string
	select {
	case scope = <-scopes:
	case <-ctx.Done():
		t.Fatal("missing chat scope")
	}
	next := func() obj {
		t.Helper()
		select {
		case e := <-events:
			return e
		case <-ctx.Done():
			t.Fatal("missing goal event")
		}
		return nil
	}
	args := obj{"agentId": id, "scope": scope}
	subscribe := func(target obj) {
		t.Helper()
		if err := s.Subscribe("goal", "goal", target); err != nil {
			t.Fatal("subscription failed")
		}
	}
	subscribe(obj{"agentId": id, "scope": "old"})
	if item := next(); item["done"] != true || item["error"] != errDisconnected.Error() {
		t.Fatal("stale subscription was accepted")
	}
	subscribe(args)
	if next()["value"] != true {
		t.Fatal("no baseline")
	}
	created, err := s.Tool(ctx, "goals/create", obj{"agentId": id, "request": obj{"objective": "Goal fixture", "maxGoalRounds": 1}})
	if err != nil {
		t.Fatal("task page goal creation failed")
	}
	if next()["value"] != true {
		t.Fatal("missing invalidation")
	}
	if _, err := s.Tool(ctx, "goals/pause", obj{"agentId": id, "scope": scope, "ref": created.(obj)["ref"]}); err != nil {
		t.Fatal("dock pause failed")
	}
	if next()["value"] != true {
		t.Fatal("missing pause invalidation")
	}
	goal, err := s.Tool(ctx, "goals/get", args)
	if err != nil || goal.(obj)["phase"] != "paused" {
		t.Fatal("pause not committed")
	}
	ref := obj{"id": goal.(obj)["id"], "revision": goal.(obj)["revision"]}
	if _, err := s.Tool(ctx, "goals/edit", obj{
		"agentId": id, "scope": scope, "ref": ref,
		"request": obj{"objective": "Updated fixture"},
	}); err != nil {
		t.Fatal("dock edit failed")
	}
	updated, err := s.Tool(ctx, "goals/get", args)
	if err != nil || updated.(obj)["phase"] != "paused" || updated.(obj)["objective"] != "Updated fixture" ||
		updated.(obj)["maxGoalRounds"] != goal.(obj)["maxGoalRounds"] || updated.(obj)["revision"] == ref["revision"] {
		t.Fatal("editing changed the phase or round cap, or did not advance the goal")
	}
	ref["revision"] = updated.(obj)["revision"]
	s.Unwatch(watchConnection(t, s))
	for next()["done"] != true {
	}
	if _, err := s.Tool(ctx, "goals/clear", obj{"agentId": id, "scope": scope, "ref": ref}); !errors.Is(err, errDisconnected) {
		t.Fatal("closed chat cleared goal")
	}
	if _, err := s.Tool(ctx, "goals/clear", obj{"agentId": id, "ref": ref}); err != nil {
		t.Fatal("task page clear failed")
	}
}
