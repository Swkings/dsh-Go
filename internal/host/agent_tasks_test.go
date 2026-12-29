package host

import (
	"context"
	"maps"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestAgentTasksHost(t *testing.T) {
	ctx, client, _ := agentFixture(t)
	client.file = "local-fixture"
	attach := func() (*Channel, fields) {
		t.Helper()
		ch, err := client.Agents(ctx, func(fields) {})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(ch.Close)
		view, err := ch.Call(ctx, "attach", fields{"key": "codex/one"})
		if err != nil || view["taskScope"] == nil || view["capabilities"].(fields)["scopedTasks"] != float64(1) {
			t.Fatal("missing attachment", err)
		}
		return ch, view
	}
	ch, view := attach()
	args := func(field, id string) fields {
		t.Helper()
		for _, raw := range view["events"].([]any) {
			e := raw.(fields)
			if e[field] == id {
				return fields{"key": view["key"], "instanceId": view["instanceId"], "taskScope": view["taskScope"], field: id, "taskRevision": e["taskRevision"]}
			}
		}
		t.Fatal("missing task")
		return nil
	}
	task := args("taskId", "compile")
	child := args("agentId", "child")
	other, _ := attach()
	if _, err := other.Call(ctx, "task-stop", task); err != errTaskStale {
		t.Fatal("borrowed scope", err)
	}
	if page, err := ch.Call(ctx, "task-output", task); err != nil || page["text"] != "tail compile" {
		t.Fatal("read output", err)
	}
	for _, delta := range []fields{{"taskId": "internal"}, {"instanceId": "other"}, {"taskRevision": -1}, {"taskScope": nil}} {
		bad := maps.Clone(task)
		maps.Copy(bad, delta)
		if _, err := ch.Call(ctx, "task-stop", bad); err != errTaskStale {
			t.Fatal("stale stop", err)
		}
	}
	child["window"] = fields{"skipFromStart": -1, "sourceCursor": "ignored"}
	newest, err := ch.Call(ctx, "subagent-history", child)
	if err != nil || newest["nextPage"] == nil || newest["sourceCursor"] != nil || newest["events"].([]any)[0].(fields)["text"] != "child" {
		t.Fatal("newest", err)
	}
	child["before"] = newest["nextPage"]
	older, err := ch.Call(ctx, "subagent-history", child)
	if err != nil || older["nextPage"] != nil || older["events"].([]any)[0].(fields)["text"] != "older" {
		t.Fatal("older", err)
	}
	if _, err := ch.Call(ctx, "subagent-history", child); err != errTaskStale {
		t.Fatal("reused cursor", err)
	}
	if answer, err := ch.Call(ctx, "subagent-stop", args("agentId", "missing")); err != nil || answer["stopped"] != false {
		t.Fatal("lost negative acknowledgement", err)
	}
	for op, params := range map[string]fields{"subagent-stop": child, "task-stop": task} {
		if answer, err := ch.Call(ctx, op, params); err != nil || answer["stopped"] != true {
			t.Fatal(op, err)
		}
		if _, err := ch.Call(ctx, op, params); err != errTaskStale {
			t.Fatal("duplicate stop", err)
		}
	}
	if _, err := ch.Call(ctx, "attach", fields{"key": view["key"]}); err != nil {
		t.Fatal(err)
	}
	if _, err := ch.Call(ctx, "task-output", task); err != errTaskStale {
		t.Fatal("old attachment", err)
	}
}

func TestAgentTasksLifecycle(t *testing.T) {
	ch := &Channel{local: true}
	caps := fields{"scopedTasks": float64(1), "tasks": true, "subagents": true}
	start := fields{"type": "task.start", "taskId": "a"}
	snapshot := fields{"key": "k", "instanceId": "i", "taskScope": "s", "capabilities": caps, "events": []any{start}}
	ch.attachSession(snapshot)
	raw, _ := ch.attachments.Load("k")
	state := raw.(*agentAttachment)
	args := fields{"key": "k", "instanceId": "i", "taskScope": "s", "taskId": "a", "taskRevision": start["taskRevision"]}
	apply := func(events ...any) { state.observe(fields{"instanceId": "i", "events": events}) }
	refused := func(op string) {
		t.Helper()
		if _, err := ch.Call(t.Context(), op, args); err != errTaskStale {
			t.Fatal(op, err)
		}
	}
	apply(fields{"type": "task.update", "taskId": "a", "patch": fields{"background": false}})
	refused("task-stop")
	refused("task-output")
	apply(fields{"type": "task.update", "taskId": "a", "patch": fields{"background": true}}, fields{"type": "tasks.snapshot", "taskIds": []any{"b"}})
	refused("task-stop")
	apply(start)
	refused("task-stop")
	args["taskRevision"] = start["taskRevision"]
	apply(fields{"type": "task.end", "taskId": "a"})
	refused("task-stop")
	lane := fields{"type": "subagent.start", "agentId": "x"}
	apply(lane)
	args["taskRevision"] = lane["taskRevision"]
	args["agentId"] = "x"
	refused("subagent-history")
	latest := fields{"type": "subagent.start", "parentCallId": "x", "agentId": "replacement"}
	apply(latest)
	refused("subagent-stop")
	args["agentId"], args["taskRevision"] = "replacement", latest["taskRevision"]
	apply(fields{"type": "subagent.end", "agentId": "replacement"})
	refused("subagent-stop")
	for _, local := range []bool{false, true} {
		ch.local = local
		if local {
			delete(caps, "scopedTasks")
		}
		view := maps.Clone(snapshot)
		ch.attachSession(view)
		if view["taskScope"] != nil {
			t.Fatal("unsupported session")
		}
		refused("task-output")
	}
}

func TestAgentTasksUnknownStopAndReplacedRead(t *testing.T) {
	var count atomic.Int32
	started := make(chan struct{})
	client := channelPeer(t, func(ctx context.Context, ws *websocket.Conn) {
		wsjson.Write(ctx, ws, fields{"op": "ready", "v": 1})
		var delayed any
		for {
			var cmd fields
			if wsjson.Read(ctx, ws, &cmd) != nil {
				return
			}
			result := fields{}
			switch cmd["op"] {
			case "attach":
				result = fields{"key": "k", "instanceId": "i", "taskScope": "s", "capabilities": fields{"tasks": true, "scopedTasks": 1}, "events": []any{fields{"type": "task.start", "taskId": "a"}}}
			case "task-stop":
				count.Add(1)
				result["stopped"] = "bad"
			case "task-output":
				delayed = cmd["id"]
				close(started)
				continue
			}
			wsjson.Write(ctx, ws, fields{"ok": true, "id": cmd["id"], "result": result})
			if delayed != nil {
				wsjson.Write(ctx, ws, fields{"ok": true, "id": delayed, "result": fields{"text": "obsolete"}})
				return
			}
		}
	})
	client.file = "fixture"
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ch, err := client.Agents(ctx, func(fields) {})
	if err != nil {
		t.Fatal(err)
	}
	defer ch.Close()
	args := fields{"key": "k", "instanceId": "i", "taskScope": "s", "taskId": "a", "taskRevision": 1}
	if _, err := ch.Call(ctx, "attach", fields{"key": "k"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []error{errStopUnknown, errTaskStale} {
		if _, err := ch.Call(ctx, "task-stop", args); err != want {
			t.Fatal(err)
		}
	}
	if count.Load() != 1 {
		t.Fatal("duplicate command")
	}
	outcome := make(chan error, 1)
	go func() { _, err := ch.Call(ctx, "task-output", args); outcome <- err }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := ch.Call(ctx, "detach", fields{"key": "k"}); err != nil {
		t.Fatal(err)
	}
	if err := <-outcome; err != errTaskStale {
		t.Fatal("late output", err)
	}
}
