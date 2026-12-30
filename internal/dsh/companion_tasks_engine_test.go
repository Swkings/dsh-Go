//go:build linux

package dsh

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestCompanionTasksEngine(t *testing.T) {
	c := companionEngine(t, true)
	ctx := t.Context()
	var store string
	run := func(op string, p object) object {
		t.Helper()
		if store != "" {
			p["hostStoreId"] = store
		}
		v, err := c.Companion(ctx, op, p)
		if err != nil {
			t.Fatal(op, err)
		}
		return v
	}
	memory := run("state", nil)
	capabilities := run("taskCapabilities", nil)
	store = str(capabilities["hostStoreId"])
	if store == "" || store == memory["storeId"] || !slices.Contains(list(capabilities["kinds"]), any(findTask)) || capabilities["sourceRead"] != true {
		t.Fatal("expected a separate durable task store with find and source read", capabilities["reason"])
	}
	dir := t.TempDir()
	const original = "本地草稿\n\n仅测试原文。\n"
	path := filepath.Join(dir, "甲.md")
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	date := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, date, date); err != nil {
		t.Fatal(err)
	}
	folder := run("taskFolder", object{"path": dir})
	run("taskInput", object{"folderRef": folder["folderRef"], "name": "甲.md"})
	args := object{"folderRef": folder["folderRef"], "scope": "currentLevel", "localDate": "2026-11-20", "timeZone": "UTC",
		"dateBy": "modified", "extensions": []string{"md", "txt"}}
	create := func(kind string, args object, after string) object {
		t.Helper()
		doc := run("createTask", object{"taskId": uuid(), "kind": kind, "args": args,
			"origin":        object{"sourceSessionId": "companion", "messageId": uuid(), "itemNo": 0},
			"hostSessionId": nil, "deadlineAtMs": nil, "afterExit": after, "allowQueue": false})
		return object{"taskId": doc["taskId"], "hostExecutionId": doc["hostExecutionId"]}
	}
	wait := func(target object, rev float64) object {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for {
			snap := run("task", target)
			if snap["taskRev"] != rev {
				t.Fatal("wrong task revision")
			}
			if snap["state"] == "done" {
				return snap
			}
			if time.Now().After(deadline) || snap["state"] == "failed" {
				t.Fatal("task did not complete", snap["kind"], snap["state"], snap["waitReason"])
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
	target := create(findTask, args, "continue")
	find := func(rev float64) []any {
		t.Helper()
		for _, row := range list(wait(target, rev)["steps"]) {
			step := obj(row)
			if step["stepKey"] == "readInputs" && step["taskRev"] == rev {
				return list(obj(obj(step["result"])["completion"])["matches"])
			}
		}
		t.Fatal("missing find receipt")
		return nil
	}
	matches := find(1)
	if len(matches) != 1 || obj(matches[0])["openable"] != true || obj(matches[0])["relativePath"] != "甲.md" {
		t.Fatal("expected one readable draft")
	}
	ref := maps.Clone(target)
	ref["sourceRef"] = obj(matches[0])["sourceRef"]
	read := func() {
		t.Helper()
		source := run("taskSource", ref)
		if source["status"] != "available" || source["content"] != original || source["version"] != obj(matches[0])["version"] || source["taskRev"] != 1.0 {
			t.Fatal("source version or text changed")
		}
	}
	read()
	edit := maps.Clone(target)
	edit["kind"], edit["operationId"], edit["expectedTaskRev"] = findTask, uuid(), 1.0
	args["localDate"] = "2026-11-19"
	edit["changes"] = object{"args": args, "deadlineAtMs": nil, "afterExit": "continue", "allowQueue": false}
	run("amendTask", edit)
	if other := find(2); other == nil || len(other) != 0 {
		t.Fatal("wrong results for amended date")
	}
	edit["operationId"], edit["expectedTaskRev"] = uuid(), 2.0
	run("cancelTask", edit)
	read()
	page := run("tasks", object{})
	rows := list(page["tasks"])
	if len(rows) != 1 || obj(rows[0])["taskRev"] != 3.0 || obj(rows[0])["hostExecutionId"] != target["hostExecutionId"] {
		t.Fatal("expected one execution across amendments and reads")
	}
	if err := os.WriteFile(path, []byte("different content"), 0600); err != nil {
		t.Fatal(err)
	}
	if source := run("taskSource", ref); source["status"] != "changed" || source["content"] != nil {
		t.Fatal("replaced source leaked into an old task")
	}

	// Use the real Host's pause path to test the other task agreements.
	// Do not grant foreground execution or ask a model to inspect a file.
	for _, name := range []string{"a.txt", "b.txt", "c.txt", "d.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("日期：2026-11-20\n项目：交通\n金额：CNY 128.50\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var receipts object
	for _, kind := range []string{notesTask, compareTask, receiptTask} {
		folderRef := folder["folderRef"]
		bind := func(name string) object {
			bound := run("taskInput", object{"folderRef": folderRef, "kind": kind, "name": name})
			return object{"sourceRef": bound["sourceRef"], "version": bound["version"]}
		}
		var args object
		switch kind {
		case notesTask:
			args = object{"folderRef": folderRef, "localDate": "2026-11-20", "timeZone": "UTC", "dateBy": "modified",
				"outputDirRef": folderRef, "outputName": "todo.md", "writeMode": "createNew"}
		case compareTask:
			args = object{"a": bind("a.txt"), "b": bind("b.txt"), "maxHighlights": 3}
		case receiptTask:
			args = object{"inputs": []object{bind("a.txt"), bind("b.txt"), bind("c.txt"), bind("d.txt")},
				"outputDirRef": folderRef, "outputName": "sheet.xlsx", "writeMode": "createNew"}
			receipts = args
		}
		target := create(kind, args, "pause")
		waiting := run("task", target)
		if waiting["kind"] != kind || waiting["state"] != "waiting" || len(list(waiting["steps"])) != 0 {
			t.Fatal(kind, "paused agreement started unexpectedly")
		}
		target["operationId"], target["kind"], target["expectedTaskRev"] = uuid(), kind, 1
		run("cancelTask", target)
		if cancelled := run("task", target); cancelled["state"] != "cancelled" || cancelled["taskRev"] != 2.0 || len(list(cancelled["steps"])) != 0 {
			t.Fatal(kind, "unexpected state after cancelling paused agreement")
		}
	}

	// The Host creates this sheet deterministically without using a model.
	job := create(receiptTask, receipts, "continue")
	artifacts := list(wait(job, 1)["artifacts"])
	if len(artifacts) != 1 {
		t.Fatal("expected one workbook")
	}
	job["artifact"] = artifacts[0]
	result := run("taskWorkbook", job)
	originalSheet := filepath.Join(dir, "sheet.xlsx")
	raw, err := os.ReadFile(originalSheet)
	if err != nil || !bytes.Equal(result["content"].([]byte), raw) || result["relativePath"] != "sheet.xlsx" {
		t.Fatal("workbook does not match the published original")
	}
	book, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal("invalid workbook", err)
	}
	sheet, err := fs.ReadFile(book, "xl/worksheets/sheet1.xml")
	if err != nil || bytes.Count(sheet, []byte("交通")) != 4 {
		t.Fatal("missing receipt rows", err)
	}
	if err := os.WriteFile(originalSheet, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if v, err := c.Companion(ctx, "taskWorkbook", job); v != nil || err == nil || err.Error() != "companion/task-artifact-changed" {
		t.Fatal("replaced workbook not rejected", err)
	}
}
