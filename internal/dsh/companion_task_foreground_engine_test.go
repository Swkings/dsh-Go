//go:build linux

package dsh

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestCompanionTaskForegroundEngine(t *testing.T) {
	c := companionEngine(t, true)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	caps, err := c.Companion(ctx, "taskCapabilities", nil)
	if err != nil || caps["notesForeground"] != true {
		t.Fatal("no foreground support", err)
	}
	run := func(op string, p object) object {
		t.Helper()
		p["hostStoreId"] = caps["hostStoreId"]
		v, err := c.Companion(ctx, op, p)
		if err != nil {
			t.Fatal(op, err)
		}
		return v
	}
	// With no eligible input the real runner stops before the model stage.
	dir := t.TempDir()
	folder := run("taskFolder", object{"path": dir})
	origin := object{"sourceSessionId": uuid(), "messageId": uuid(), "itemNo": 0}
	args := object{"folderRef": folder["folderRef"], "outputDirRef": folder["folderRef"],
		"localDate": "2026-11-20", "timeZone": "UTC", "dateBy": "modified", "writeMode": "createNew", "outputName": "todo.md"}
	task := run("createTask", object{"kind": notesTask, "taskId": uuid(), "hostSessionId": nil, "origin": origin,
		"deadlineAtMs": nil, "afterExit": "pause", "allowQueue": false, "args": args})
	if task["state"] != "waiting" || len(list(task["steps"])) != 0 {
		t.Fatal("paused task unexpectedly started")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal("expected an empty notes folder")
	}
	p := object{"kind": notesTask, "taskId": task["taskId"], "hostExecutionId": task["hostExecutionId"],
		"expectedTaskRev": task["taskRev"], "expectedArgs": args, "origin": origin, "foregroundId": uuid()}
	last := run("runTaskForeground", p)
	current := run("task", p)
	if !reflect.DeepEqual(last, current) || last["waitReason"] != "no_matching_inputs" || len(list(last["artifacts"])) != 0 {
		t.Fatal("missing final selection receipt", last["state"], last["waitReason"])
	}
	for _, raw := range list(last["steps"]) {
		if obj(raw)["stepKey"] != "selectInputs" {
			t.Fatal("advanced past input selection")
		}
	}
}
