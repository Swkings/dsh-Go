package dsh

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The original Flutter capture includes a read window, successive edits,
// whole-file writes and an isError result with no separate error object.
func TestFileChangesDartTranscript(t *testing.T) {
	raw, err := os.ReadFile("../../app/test/chat/fixtures/follow_file_changes.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var emitted []Message
	state := transcript{emit: func(e Event) {
		if e.Type == "append" {
			emitted = append(emitted, *e.Message)
		}
	}}
	var records []any
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		var item object
		if err := json.Unmarshal(line, &item); err != nil {
			t.Fatal(err)
		}
		if err := state.apply(delivery{item: item}); err != nil {
			t.Fatal(err)
		}
		if item["type"] == "snapshot" {
			records = append(records, list(item["records"])...)
		} else {
			records = append(records, item)
		}
	}
	changes := func(rows []Message) map[int64]*FileChange {
		out := make(map[int64]*FileChange)
		for _, m := range rows {
			if m.FileChange == nil {
				continue
			}
			if m.Role != "tool" || m.ToolStart || m.ToolFailed {
				t.Fatal("change emitted outside successful result")
			}
			out[m.Seq] = m.FileChange
		}
		return out
	}
	expected := changes(emitted)
	if len(expected) != 4 || !expected[12].Created || expected[12].Hunks[0].NewStart != 1 ||
		expected[14].Path != "/root/workspace/app/lib/auth/login_controller.dart" || expected[14].Turn != 1 ||
		expected[14].Hunks[0].NewStart != 7 || expected[16].Hunks[0].NewStart != 1 ||
		expected[27].Created || expected[27].Turn != 2 || expected[27].Hunks[0].OldStart != 2 || expected[27].Hunks[0].NewStart != 2 {
		t.Fatal("edit paths, start lines or turn attribution diverged")
	}
	stats := make(map[string][2]int)
	for _, change := range expected {
		counts := stats[change.Path]
		for _, h := range change.Hunks {
			for _, line := range h.Lines {
				switch line[0] {
				case '+':
					counts[0]++
				case '-':
					counts[1]++
				}
			}
		}
		stats[change.Path] = counts
	}
	if len(stats) != 2 || stats[expected[12].Path] != [2]int{11, 0} || stats[expected[14].Path] != [2]int{8, 3} {
		t.Fatal("file totals differ from Flutter", stats)
	}
	if !slices.ContainsFunc(emitted, func(m Message) bool { return m.Seq == 29 && m.ToolFailed && m.FileChange == nil }) {
		t.Fatal("failed CHANGELOG edit was treated as successful")
	}
	var page transcript
	history, _, err := page.readPage(object{"records": records}, 31)
	if err != nil || !reflect.DeepEqual(changes(history.Messages), expected) {
		t.Fatal("history lost file metadata", err)
	}
	// A snapshot can end between dispatch and result.
	var combined []Message
	replay := transcript{emit: func(event Event) {
		combined = append(combined, event.Messages...)
		if event.Type == "append" {
			combined = append(combined, *event.Message)
		}
	}}
	if err := replay.snapshot(object{"records": records[:14], "cursor": 13.}); err != nil {
		t.Fatal(err)
	}
	for _, item := range records[14:] {
		if err := replay.apply(delivery{item: item}); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(changes(combined), expected) {
		t.Fatal("snapshot and live state diverged")
	}
}

func editCall(name string, args any) object {
	return object{"type": "tool/call", "data": object{"name": name, "callId": "reused", "arguments": args}}
}

func editResult(at float64, meta object) object {
	return object{"type": "tool/result", "sourceEventSeqs": []any{at}, "data": object{
		"message": object{"source": object{"callId": "reused"}, "isError": false, "content": []any{object{"type": "text", "text": "done"}}}, "meta": meta,
	}}
}

func TestFileChangesUseCommittedCall(t *testing.T) {
	var f fileTrace
	call := editCall("write", `{"path":"src/index.ts","content":"first","other":"private"}`)
	result := func(seq float64) object { return editResult(seq, object{"operation": "create"}) }
	start := f.message(call, 1)
	if data, _ := json.Marshal(start); strings.Contains(string(data), "private") || strings.Contains(string(data), "first") {
		t.Fatal("exposed unconfirmed file body")
	}
	f.message(editCall("write", object{"file_path": "test/index.ts", "content": "second"}), 2)
	legacy := result(1)
	delete(legacy, "sourceEventSeqs")
	replacement := result(1)
	replacement["surfaceOp"] = object{"op": "replace"}
	malformed := result(1)
	malformed["sourceEventSeqs"] = "1"
	otherID := result(1)
	obj(obj(otherID["data"])["message"])["toolCallId"] = "different"
	for _, input := range []object{result(0), legacy, replacement, otherID} {
		if row := f.message(input, 3); row != nil && row.FileChange != nil {
			t.Fatal("ambiguous or mismatched result acquired an edit")
		}
	}
	for _, tc := range []struct {
		seq           float64
		path, content string
	}{{2, "test/index.ts", "+second"}, {1, "src/index.ts", "+first"}} {
		row := f.message(result(tc.seq), 4)
		if change := row.FileChange; change == nil || change.Path != tc.path || !slices.Equal(change.Hunks[0].Lines, []string{tc.content}) {
			t.Fatal("matched a reused ID to the wrong path")
		}
		if data, _ := json.Marshal(row); strings.Contains(string(data), "private") || strings.Contains(string(data), "arguments") {
			t.Fatal("leaked unrelated tool input")
		}
		if row := f.message(result(tc.seq), 5); row.FileChange != nil {
			t.Fatal("settled the same operation twice")
		}
	}
	f.message(call, 6)
	if row := f.message(malformed, 7); row.FileChange != nil {
		t.Fatal("malformed source matched by provider ID")
	}
	f.message(object{"type": "turn/end"}, 8)
	if row := f.message(legacy, 9); row.FileChange != nil {
		t.Fatal("unsettled call crossed turn boundary")
	}
}

func TestFileChangesSkipDeniedAndNonEdits(t *testing.T) {
	call := editCall("write", object{"file_path": "f", "content": "private"})
	result := editResult(1, object{"operation": "create"})
	for _, outcome := range []string{"cancelled", "unavailable", "rejected", "allowed-once"} {
		var f fileTrace
		f.message(call, 1)
		f.message(object{"type": "approval/asked", "data": object{"id": "a", "callId": "reused"}}, 2)
		f.message(object{"type": "approval/decided", "data": object{"id": "a", "outcome": outcome}}, 3)
		if row := f.message(result, 4); (row.FileChange != nil) != (outcome == "allowed-once") {
			t.Fatal("wrong outcome", outcome)
		}
	}
	for _, input := range []object{
		editCall("bash", object{"command": "write", "path": "f"}),
		editCall("write", "{not valid"),
		editCall("write", object{"path": "a\n+++ b/else", "content": "bad"}),
		editCall("str_replace_editor", object{"path": "f", "command": "view"}),
		editCall("edit", object{"path": "f"}),
	} {
		var f fileTrace
		f.message(input, 1)
		if row := f.message(result, 2); row.FileChange != nil {
			t.Fatal("non-edit produced a patch")
		}
	}
	var f fileTrace
	f.message(call, 1)
	failed := maps.Clone(result)
	failed["data"] = maps.Clone(obj(result["data"]))
	obj(failed["data"])["error"] = object{"code": "permission-denied"}
	if row := f.message(failed, 2); row.FileChange != nil || !row.ToolFailed {
		t.Fatal("error still projected")
	}
}

func TestFileChangesPlaceBlocks(t *testing.T) {
	var f fileTrace
	perform := func(name string, args, meta object) *FileChange {
		t.Helper()
		f.message(editCall(name, args), 1)
		return f.message(editResult(1, meta), 2).FileChange
	}
	first := perform("str_replace_editor", object{"command": "create", "path": "/root/workspace/src/a", "file_text": "a\r\n\nb\n\n"}, nil)
	if !first.Created || !slices.Equal(first.Hunks[0].Lines, []string{"+a\r", "+", "+b", "+"}) {
		t.Fatal("CRLF or trailing blank lines lost")
	}
	inserted := perform("str_replace_editor", object{"command": "insert", "path": "./src/a", "insert_line": 2., "new_str": "between"}, nil)
	if inserted.Hunks[0].NewStart != 3 {
		t.Fatal("wrong insert position")
	}
	edited := perform("str_replace_editor", object{"command": "str_replace", "path": "src/a", "old_str": "b", "new_str": "c"}, nil)
	if h := edited.Hunks[0]; h.NewStart != 4 || h.OldStart != 4 || !slices.Equal(h.Lines, []string{"-b", "+c"}) {
		t.Fatal("position after insertion")
	}
	if perform("bash", object{"command": "noop"}, nil) != nil {
		t.Fatal("shell counted as edit")
	}
	args := object{"file_path": "src/a", "old_string": "c", "new_string": "d"}
	if h := perform("edit", args, nil).Hunks[0]; h.OldStart != 0 || h.NewStart != 0 {
		t.Fatal("inferred a stale location")
	}
	meta := object{"diffs": []any{object{"oldText": "old", "newText": "first\nsecond"}, object{"oldText": "last", "newText": "finish"}}}
	read := editResult(1, nil)
	obj(obj(read["data"])["message"])["content"] = []any{object{"type": "text", "text": "<file>\n8: old\n9: last\n</file>"}}
	f.message(editCall("read", object{"file_path": "./src/a"}), 1)
	f.message(read, 2)
	h := perform("edit", args, meta).Hunks
	if len(h) != 2 || h[0].NewStart != 8 || h[1].OldStart != 9 || h[1].NewStart != 10 || !slices.Equal(h[0].Lines, []string{"-old", "+first", "+second"}) {
		t.Fatal("did not apply Host hunks or adjust later coordinates")
	}
	perform("write", object{"path": "src/a", "content": "c\nc\n"}, object{"operation": "update"})
	if h := perform("edit", args, nil).Hunks[0]; h.NewStart != 0 {
		t.Fatal("numbered an ambiguous edit")
	}
	empty := perform("write", object{"path": "f", "content": ""}, object{"operation": "create"})
	if !empty.Created || empty.Hunks[0].Lines == nil || len(empty.Hunks[0].Lines) != 0 {
		t.Fatal("lost empty creation")
	}
	large := strings.Repeat("x\n", 400)
	if len(editTextBlock(large, large).lines()) != 802 {
		t.Fatal("large block did not take the bounded fallback")
	}
}
