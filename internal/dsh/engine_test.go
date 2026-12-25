package dsh_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

// No provider, API key or user data is needed. The isolated web profile may
// legitimately omit the optional deletion bridge.
func TestEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	client, err := dsh.Login(ctx, base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	id, err := client.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = client.Rename(ctx, id, "Go 集成测试"); err != nil {
		t.Fatal(err)
	}
	rows, err := client.Sessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].SessionID != id || rows[0].Title != "Go 集成测试" {
		t.Fatal("session/list missed the renamed session")
	}
	events := make(chan dsh.Event, 32)
	done := make(chan error, 1)
	watch, stop := context.WithCancel(ctx)
	defer stop()
	go func() { done <- client.Watch(watch, id, func(event dsh.Event) { events <- event }) }()
	wait := func(kind string) dsh.Event {
		t.Helper()
		for {
			select {
			case e := <-events:
				if e.Type == kind && e.SessionID == id {
					return e
				}
			case err := <-done:
				t.Fatalf("watch ended before %s: %v", kind, err)
			case <-ctx.Done():
				t.Fatalf("timed out waiting for %s", kind)
			}
		}
	}
	snapshot := wait("snapshot")
	if _, err = client.History(ctx, id, snapshot.BeforeSeq); err != nil {
		t.Fatal(err)
	}
	// Only the durable inbox echo is asserted. An isolated profile has no
	// provider credential to produce a model reply.
	const requestID = "a1ef6cc9-4a25-48b4-85b4-37566c5ecb1c"
	if err = client.Prompt(ctx, id, "test", requestID); err != nil {
		t.Fatal(err)
	}
	entry := wait("append").Message
	if entry.Role != "user" || entry.Text != "test" || entry.RequestID != requestID {
		t.Fatalf("missing prompt receipt, role %q", entry.Role)
	}
	if err = client.Cancel(ctx, id); err != nil {
		t.Fatal(err)
	}
	stop()
	if err = <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	canDelete, err := client.CanDelete(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if canDelete {
		if err = client.Delete(ctx, id); err != nil {
			t.Fatal(err)
		}
		if rows, err = client.Sessions(ctx); err != nil || len(rows) != 0 {
			t.Fatal("session remained after confirmed deletion", err)
		}
	} else {
		if err = client.Delete(ctx, id); err == nil {
			t.Fatal("deletion accepted without a bridge")
		}
		if rows, err = client.Sessions(ctx); err != nil || len(rows) != 1 {
			t.Fatal("unavailable deletion changed session/list", err)
		}
	}
}

// These operations stay inside the temporary Host. The schedule is deliberately
// in the future so the test can verify CRUD without invoking a model.
func TestEngineTools(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	c, err := dsh.Login(ctx, base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	id, err := c.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	type object = map[string]any
	call := func(method string, args object) any {
		t.Helper()
		value, err := c.Call(ctx, method, args)
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		return value
	}
	task := call("schedule/create", object{"request": object{
		"title": "Go integration", "prompt": "test",
		"timing": object{"kind": "every", "every_seconds": 86400},
		"target": object{"kind": "session", "sessionId": id},
	}}).(object)
	taskID := task["id"]
	update := func(action string, patch object) object {
		request := object{"id": taskID, "action": action, "expectedUpdatedAt": task["updatedAt"]}
		if patch != nil {
			request["patch"] = patch
		}
		return call("schedule/edit", object{"request": request}).(object)
	}
	task = update("update", object{"active": false})
	if task["status"] != "paused" {
		t.Fatalf("schedule was not paused: %v", task["code"])
	}
	if entries := call("schedule/catalog", nil).([]any); len(entries) != 1 {
		t.Fatal("missing schedule")
	}
	history := call("schedule/history", object{"request": object{"id": taskID, "limit": 20}}).(object)
	if len(history["records"].([]any)) != 0 {
		t.Fatal("unexpected delivery")
	}
	if update("delete", nil)["deleted"] != true {
		t.Fatal("schedule removal not acknowledged")
	}
	if entries := call("schedule/catalog", nil).([]any); len(entries) != 0 {
		t.Fatal("schedule removal not persisted")
	}
	if value := call("goals/get", object{"agentId": id}); value != nil {
		t.Fatal("unexpected goal")
	}
	goal := call("goals/create", object{"agentId": id, "request": object{"objective": "Go integration", "maxGoalRounds": 1}}).(object)
	ref := goal["ref"]
	paused := call("goals/pause", object{"agentId": id, "ref": ref}).(object)
	if paused["phase"] != "paused" {
		t.Fatal("goal was not paused")
	}
	call("goals/clear", object{"agentId": id, "ref": object{"id": paused["id"], "revision": paused["revision"]}})
	if value := call("goals/get", object{"agentId": id}); value != nil {
		t.Fatal("goal remained after clear")
	}
	jobs, stop := context.WithCancel(ctx)
	defer stop()
	err = c.Subscribe(jobs, "job/list", object{"request": object{"sessionId": id}}, func(v any) {
		if len(v.(object)["jobs"].([]any)) != 0 {
			t.Fatal("unexpected jobs")
		}
		stop()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
