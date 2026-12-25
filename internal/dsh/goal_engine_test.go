package dsh

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

// Both clients point at a new local profile. Never prompt a model.
func TestEngineGoalWatch(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	login := func() *Client {
		client, err := Login(ctx, base, token)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(client.Close)
		return client
	}
	reader, writer := login(), login()
	id, err := writer.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	watch, stop := context.WithCancel(ctx)
	defer stop()
	changes := make(chan struct{}, 32)
	end := make(chan error, 1)
	go func() {
		end <- reader.WatchGoal(watch, id, func() { changes <- struct{}{} })
	}()
	wait := func(phase, objective string) object {
		t.Helper()
		for {
			select {
			case <-ctx.Done():
				t.Fatalf("no goal update for %q", phase)
			case err := <-end:
				t.Fatalf("goal watch stopped: %v", err)
			case <-changes:
				goal, err := reader.Goal(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				if str(goal["phase"]) == phase && str(goal["objective"]) == objective {
					return goal
				}
			}
		}
	}
	write := func(verb string, ref object, objective string) object {
		t.Helper()
		args := object{"agentId": id}
		if ref != nil {
			args["ref"] = ref
		}
		if objective != "" {
			args["request"] = object{"objective": objective, "maxGoalRounds": 2}
		}
		result, err := writer.Call(ctx, "goals/"+verb, args)
		if err != nil {
			t.Fatalf("%s: %v", verb, err)
		}
		return obj(result)
	}
	ref := func(goal object) object {
		return object{"id": goal["id"], "revision": goal["revision"]}
	}

	wait("", "")
	// A second observer uses the same mux. Cancelling it must not take
	// down the first observer or consume any of its subsequent updates.
	other, detach := context.WithCancel(ctx)
	defer detach()
	updates := make(chan struct{}, 16)
	detached := make(chan error, 1)
	go func() {
		detached <- reader.WatchGoal(other, id, func() { updates <- struct{}{} })
	}()
	otherUpdate := func() {
		t.Helper()
		select {
		case <-updates:
		case err := <-detached:
			t.Fatal("second observation failed", err)
		case <-ctx.Done():
			t.Fatal("second observer missed update")
		}
	}
	otherUpdate()
	created := obj(write("create", nil, "initial")["ref"])
	initial := wait("active", "initial")
	if initial["id"] != created["id"] || initial["revision"] != created["revision"] || str(initial["activation"]) == "" {
		t.Fatal("goals/get did not return the live activation and created revision")
	}
	otherUpdate()
	detach()
	select {
	case err := <-detached:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("second observer did not detach")
	}
	write("edit", created, "updated")
	updated := wait("active", "updated")
	if updated["revision"] == created["revision"] || updated["id"] != created["id"] {
		t.Fatal("new revision not observed")
	}
	_, err = reader.Call(ctx, "goals/pause", object{"agentId": id, "ref": created})
	// The web gateway may collapse GOAL_STALE_REVISION into gateway/internal.
	// Check the durable state rather than treating that code as proof of rejection.
	if _, ok := errors.AsType[*RemoteError](err); !ok {
		t.Fatalf("Host did not reject a stale revision: %T", err)
	}
	if current, err := reader.Goal(ctx, id); err != nil || current["phase"] != "active" || current["revision"] != updated["revision"] {
		t.Fatal("stale pause changed the edited goal")
	}
	write("pause", ref(updated), "")
	paused := wait("paused", "updated")
	write("clear", ref(paused), "")
	wait("", "")
	write("create", nil, "replacement")
	replacement := wait("active", "replacement")
	if replacement["id"] == paused["id"] {
		t.Fatal("old goal after replacement")
	}
	if _, err := reader.Call(ctx, "goals/clear", object{"agentId": id, "ref": ref(paused)}); err == nil {
		t.Fatal("stale clear affected replacement")
	}
	if current, err := reader.Goal(ctx, id); err != nil || current["id"] != replacement["id"] {
		t.Fatal("replacement lost")
	}
	stop()
	select {
	case err := <-end:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("goal observation not released")
	}
}
