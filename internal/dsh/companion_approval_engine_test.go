//go:build linux

package dsh

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCompanionApprovalEngine(t *testing.T) {
	c := companionEngine(t, true)
	ctx := t.Context()
	if _, err := c.link(ctx); err != nil {
		t.Fatal("could not receive host requests")
	}
	caps, err := c.Companion(ctx, "taskCapabilities", nil)
	if err != nil {
		t.Fatal(err)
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

	// DSH grants workspace-write to /tmp as well as its own working
	// directory. Use a fresh empty sibling outside both for the output.
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if rel, err := filepath.Rel("/tmp", root); err == nil && filepath.IsLocal(rel) {
		t.Skip("test checkout is inside DSH's writable temporary area")
	}
	out, err := os.MkdirTemp(root, ".task-approval-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(out) })
	dir := t.TempDir()
	input := run("taskFolder", object{"path": dir})
	output := run("taskFolder", object{"path": out})
	var inputs []object
	for _, name := range []string{"a.txt", "b.txt", "c.txt", "d.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("日期：2026-11-20\n项目：交通\n金额：CNY 128.50\n"), 0600); err != nil {
			t.Fatal(err)
		}
		bound := run("taskInput", object{"kind": receiptTask, "folderRef": input["folderRef"], "name": name})
		inputs = append(inputs, object{"sourceRef": bound["sourceRef"], "version": bound["version"]})
	}
	const name = "test-sheet.xlsx"
	created := run("createTask", object{
		"taskId": uuid(), "kind": receiptTask, "hostSessionId": nil, "afterExit": "continue", "allowQueue": false,
		"origin": object{"sourceSessionId": "companion", "messageId": uuid(), "itemNo": 0},
		"args":   object{"inputs": inputs, "outputDirRef": output["folderRef"], "outputName": name, "writeMode": "createNew"},
	})
	key := object{"taskId": created["taskId"], "hostExecutionId": created["hostExecutionId"]}
	wait := func(reason string) object {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for {
			s := run("task", key)
			if s["state"] == "waiting" && s["waitReason"] == reason && (reason != "approval" || s["approval"] != nil) {
				return s
			}
			if time.Now().After(deadline) || s["state"] == "done" || s["state"] == "failed" {
				t.Fatal("missing task approval state", reason, s["state"], s["waitReason"])
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
	s := wait("approval")
	key["approval"], key["kind"], key["expectedTaskRev"] = s["approval"], receiptTask, s["taskRev"]
	// The Host persists the binding before it delivers the waterfall event.
	deadline := time.Now().Add(3 * time.Second)
	var card object
	for {
		card, err = c.Companion(ctx, "taskApproval", key)
		if !errors.Is(err, errNotPending) || time.Now().After(deadline) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	event, ok := card["event"].(Event)
	if err != nil || !ok || event.ToolName != "companion.receipts.writeSheet" || event.EventID == "" ||
		event.EventID == obj(s["approval"])["eventId"] || event.Reason == "" && len(event.DisplayReason) == 0 {
		t.Fatal("missing live workbook approval or justification", err)
	}
	key["occurrence"], key["decision"] = event.EventID, "rejected"
	run("respondTaskApproval", key)
	rejected := wait("approval_rejected")
	if rejected["approval"] != nil || len(list(rejected["artifacts"])) != 0 {
		t.Fatal("rejected approval still pending or published a workbook")
	}
	if _, err := os.Stat(filepath.Join(out, name)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("output should not exist after rejection")
	}
}
