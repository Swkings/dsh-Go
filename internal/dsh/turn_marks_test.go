package dsh

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"
)

// Same capture and expected timings as dsh_client/test/trace_test.dart.
func TestTurnMarkCapture(t *testing.T) {
	raw, err := os.ReadFile("../../packages/dsh_client/test/fixtures/follow_approval_with_resync.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	bySeq := map[int64]object{}
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		var frame object
		if err = json.Unmarshal(line, &frame); err != nil {
			t.Fatal(err)
		}
		for _, r := range append(list(frame["records"]), frame) {
			if e := obj(obj(r)["event"]); e != nil {
				seq, _ := integer(e["seq"])
				bySeq[seq] = object{"event": e}
			}
		}
	}
	var records []any
	for i := int64(4); i <= 28; i++ {
		records = append(records, bySeq[i])
	}
	var full transcript
	page, _, err := full.readPage(object{"records": records}, 28)
	if err != nil || len(page.Turns) != 2 || len(page.Marks) != 13 {
		t.Fatalf("incomplete turn: %d marks, %v", len(page.Marks), err)
	}
	start := page.Turns[0].Time
	if page.Turns[1].Time-start != 2081 || page.Turns[1].Reason != "completed" {
		t.Fatal("turn clock or reason")
	}
	m := page.Marks
	if m[0].Time-start != 61 || m[4].First-start != 703 || m[4].Time-m[0].Time != 1538 ||
		m[4].Usage == nil || *m[4].Usage != (StepUsage{Input: 3775, Read: 6400, Output: 209}) ||
		m[11].First-start != 2079 || m[11].Time-m[10].Time != 374 ||
		m[11].Usage == nil || *m[11].Usage != (StepUsage{Input: 158, Read: 10240, Output: 2}) {
		t.Fatal("request usage or clock")
	}
	if m[5].Call == "" || m[5].Call != m[6].Call || m[6].Approval == "" || m[6].Approval != m[7].Approval || m[8].Call != m[5].Call ||
		m[7].Time-m[6].Time != 4 || m[8].Time-m[7].Time != 86 {
		t.Fatal("approval or tool join")
	}

	// Cut at every boundary, including in the middle of a pending approval.
	for i := 1; i < len(records); i++ {
		var live []TurnMark
		stream := transcript{emit: func(e Event) { live = append(live, e.Marks...) }}
		if err := stream.apply(delivery{item: object{"type": "snapshot", "records": records[:i], "cursor": float64(3 + i)}}); err != nil {
			t.Fatal(err)
		}
		for _, r := range records[i:] {
			if err := stream.apply(delivery{item: object{"type": "event", "event": obj(r)["event"]}}); err != nil {
				t.Fatal(err)
			}
		}
		if !reflect.DeepEqual(live, page.Marks) {
			t.Fatalf("missing or duplicated events after record %d", i)
		}
		var p transcript
		a, _, err := p.readPage(object{"records": records[:i]}, int64(3+i))
		if err != nil {
			t.Fatal(err)
		}
		b, _, err := p.readPage(object{"records": records[i:]}, 28)
		if err != nil || !reflect.DeepEqual(slices.Concat(a.Marks, b.Marks), page.Marks) {
			t.Fatalf("page split %d: %v", i, err)
		}
	}
}

func TestTurnMarkPrivacy(t *testing.T) {
	marks := []TurnMark{}
	for i, kind := range []string{"tool/call", "approval/asked", "approval/decided", "assistant/attempt", "assistant/message", "llm/retry", "private"} {
		data := object{"id": "private", "callId": "private", "arguments": "private", "reason": "private", "failure": "private", "usage": object{"private": "private"},
			"stream": []any{object{"type": "chunk", "time": 103.0, "chunk": object{"type": "usage"}}, object{"type": "chunk", "time": 105.0, "chunk": object{"type": "text-delta", "text": "private"}}}}
		marks = turnMark(marks, object{"type": kind, "time": 110.0, "data": data}, int64(i))
	}
	data, err := json.Marshal(marks)
	if err != nil || len(marks) != 6 || bytes.Contains(data, []byte("private")) || marks[3].First != 105 || marks[4].First != 105 {
		t.Fatal("trace must expose only timing, opaque identifiers and usage")
	}
}
