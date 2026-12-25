package dsh

import (
	"bufio"
	"encoding/json"
	"maps"
	"os"
	"testing"
)

func TestUsageCapturedReply(t *testing.T) {
	file, err := os.Open("../../packages/dsh_client/test/fixtures/control_reply_ok.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var u usagePanel
	var id string
	var baseline object
	scan := bufio.NewScanner(file)
	for scan.Scan() {
		var frame object
		if err := json.Unmarshal(scan.Bytes(), &frame); err != nil {
			t.Fatal(err)
		}
		if frame["type"] == "baseline" {
			baseline = obj(obj(frame["value"])["projections"])
			continue
		}
		// The baseline covers three sessions. Only one has live frames.
		if id == "" {
			id = str(frame["sessionId"])
			if baseline[id] == nil {
				t.Fatal("missing session baseline")
			}
			u.merge(obj(baseline[id]))
		}
		if frame["sessionId"] == id {
			seq, ok := integer(frame["seq"])
			if !ok {
				t.Fatal("missing frame sequence")
			}
			u.delta(frame, seq)
		}
	}
	if err := scan.Err(); err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{
		"uncachedInput": 10129, "output": 2, "cacheRead": 0, "cacheWrite": 0,
		"pressureTokens": 10129, "projectedTokens": 10142, "contextWindow": 1000000,
		"systemTokens": 1467, "toolsTokens": 5157, "messageTokens": 2038,
		"turns": 1, "llmMs": 1314, "toolMs": 0,
	}
	if !maps.Equal(u.view(), want) {
		t.Fatalf("unexpected usage: %v", u.view())
	}
}

func TestUsageColdMerge(t *testing.T) {
	var u usagePanel
	u.delta(object{"changes": []any{
		object{"key": "contextPressure", "val": object{"projectedTokens": 0., "contextWindow": 1000., "unknown": 4.}},
		object{"key": "sessionStats", "val": object{"turns": 2., "llmMs": 5.9, "toolMs": "private", "ttftMs": 300.}},
	}}, 12)
	first := u.view()
	u.merge(object{"asOfSeq": 11., "values": object{
		"tokenUsage":      object{"outputTokens": 15., "cacheReadTokens": 4.},
		"contextPressure": object{"projectedTokens": 800.},
		"sessionStats":    nil,
		"private":         object{"value": 99.},
	}})
	u.delta(object{"key": "tokenUsage", "value": nil}, 11)
	u.delta(object{"key": "contextBreakdown", "value": object{"systemTokens": 5.}}, 10)
	u.delta(object{"key": "contextBreakdown", "value": object{"toolsTokens": 0.}}, 12)
	want := map[string]int64{"projectedTokens": 0, "contextWindow": 1000, "llmMs": 5, "turns": 2, "output": 15, "cacheRead": 4, "toolsTokens": 0}
	if !maps.Equal(u.view(), want) || len(first) != 4 {
		t.Fatal("stale seed, wrong fields or aliased snapshot", u.view())
	}
	u.delta(object{"key": "tokenUsage", "value": object{"cacheWriteTokens": 8.}}, 13)
	u.delta(object{"key": "contextPressure", "value": nil}, 13)
	u.delta(object{"key": "contextBreakdown", "value": "private"}, 13)
	u.delta(object{"key": "sessionStats", "value": object{}}, 13)
	if !maps.Equal(u.view(), map[string]int64{"cacheWrite": 8}) {
		t.Fatal("removed fields survived", u.view())
	}
	if !u.merge(object{"asOfSeq": 14., "values": object{}}) || u.view() != nil {
		t.Fatal("empty snapshot retained old usage")
	}
	if u.delta(object{"key": "sessionStats", "value": object{"turns": 8.}}, 14) {
		t.Fatal("stale key returned")
	}
}
