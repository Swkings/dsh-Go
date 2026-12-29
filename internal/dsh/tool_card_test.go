package dsh

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// The same DSH headless run as app/test/plugins/view/plugin_tool_card_test.dart.
// Include the original sparse history, then follow the live result at seq 19.
func TestPluginViewDSHTranscript(t *testing.T) {
	raw, err := os.ReadFile("../../app/test/plugins/view/fixtures/live_tool_card.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var records []any
	var expected object
	split := 0
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		var event object
		if err := json.Unmarshal(line, &event); err != nil {
			t.Fatal(err)
		}
		if event["type"] == "tool/result" {
			expected = obj(obj(obj(event["data"])["meta"])["dsh-go/view"])
			split = len(records)
		}
		records = append(records, object{"type": "event", "event": event})
	}
	if expected["title"] != "东京 · 今天" {
		t.Fatal("missing native tool-card fixture")
	}
	check := func(messages []Message) {
		t.Helper()
		seen := 0
		for _, m := range messages {
			if m.ToolView == nil {
				continue
			}
			seen++
			if m.Role != "tool" || m.Seq != 19 || m.Text == "" || !reflect.DeepEqual(m.ToolView, expected) {
				t.Fatal("projection differs from DSH presentationMeta")
			}
			wire, _ := json.Marshal(m)
			if bytes.Contains(wire, []byte("kept")) || !bytes.Contains(wire, []byte("降水概率")) || !bytes.Contains(wire, []byte("14°")) {
				t.Fatal("wrong metadata on Wails wire")
			}
		}
		if seen != 1 {
			t.Fatalf("got %d cards, want one", seen)
		}
	}
	var loaded []Message
	state := transcript{emit: func(e Event) {
		if e.Type == "snapshot" {
			loaded = append(loaded, e.Messages...)
		}
		if e.Type == "append" {
			loaded = append(loaded, *e.Message)
		}
	}}
	if err := state.snapshot(object{"records": records[:split], "cursor": float64(18)}); err != nil {
		t.Fatal(err)
	}
	for _, item := range records[split:] {
		if err := state.apply(delivery{item: item}); err != nil {
			t.Fatal(err)
		}
	}
	check(loaded)
	page, _, err := new(transcript).readPage(object{"records": records}, 25)
	if err != nil {
		t.Fatal(err)
	}
	check(page.Messages)
	loaded = nil
	if err := state.snapshot(object{"records": records, "cursor": float64(25)}); err != nil {
		t.Fatal(err)
	}
	check(loaded)
}

func TestPluginViewOnlySuccessfulCall(t *testing.T) {
	for _, mode := range []string{"accepted", "no-text", "late", "missing", "replaced", "denied", "failure", "error", "wrong-step", "wrong-id", "reused-id"} {
		t.Run(mode, func(t *testing.T) {
			trace := fileTrace{}
			call := object{"type": "tool/call", "data": object{"name": "weather", "callId": "a", "step": float64(1)}}
			if mode != "missing" {
				trace.message(call, 1)
			}
			msg := object{"toolCallId": "a", "content": []any{object{"type": "text", "text": "plain result"}}}
			data := object{"step": float64(1), "message": msg, "meta": object{"dsh-go/view": `{"type":"text","text":"Hello"}`}}
			event := object{"type": "tool/result", "data": data}
			switch mode {
			case "accepted":
				event["sourceEventSeqs"] = []any{float64(1)}
			case "no-text":
				delete(msg, "content")
			case "late":
				trace.message(object{"type": "turn/end"}, 2)
			case "denied":
				trace.message(object{"type": "approval/asked", "data": object{"id": "r", "callId": "a"}}, 2)
				trace.message(object{"type": "approval/decided", "data": object{"id": "r", "outcome": "denied"}}, 3)
			case "replaced":
				event["surfaceOp"] = object{"op": "replace"}
			case "failure":
				msg["isError"] = true
			case "error":
				data["error"] = object{"name": "error"}
			case "wrong-id":
				msg["toolCallId"] = "b"
			case "wrong-step":
				data["step"] = float64(2)
			case "reused-id":
				trace.message(call, 2)
			}
			got := trace.message(event, 4)
			if got == nil || (mode != "no-text" && !strings.Contains(got.Text, "plain result")) {
				t.Fatal("tool result lost")
			}
			want := mode == "accepted" || mode == "no-text"
			if (got.ToolView != nil) != want || want && got.ToolView["text"] != "Hello" {
				t.Fatal("wrong card visibility")
			}
		})
	}
}
