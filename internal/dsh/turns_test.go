package dsh

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
)

// Mirrors dsh_client/test/final_answer_test.dart. Only the known pi-ai
// replay block identifies a final answer, never the text or model name.
func TestExplicitAnswer(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(object, object, object)
		want   bool
	}{
		{"valid", func(_, _, _ object) {}, true},
		{"empty", func(_, part, _ object) { part["text"] = "  " }, false},
		{"commentary", func(_, _, b object) { b["textSignature"] = `{"v":1,"phase":"commentary","id":"x"}` }, false},
		{"missing-id", func(_, _, b object) { b["textSignature"] = `{"v":1,"phase":"final_answer"}` }, false},
		{"wrong-type", func(_, _, b object) { b["type"] = "reasoning" }, false},
		{"unknown-replay", func(r, _, _ object) { obj(r["response"])["version"] = "2" }, false},
		{"misaligned", func(r, _, _ object) { r["blocks"] = list(r["blocks"])[1:] }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := object{"type": "text", "text": "reply"}
			block := object{"type": "text", "textSignature": `{"v":1,"phase":"final_answer","id":"private-block-id"}`}
			r := object{"response": object{"kind": "pi-ai", "version": 2.0}, "blocks": []any{object{"type": "reasoning"}, block}}
			tc.change(r, text, block)
			src := object{"kind": "model", "replayState": r}
			msg := object{"role": "assistant", "source": src, "content": []any{object{"type": "reasoning", "text": "reason"}, text}}
			row := durableMessage(object{"type": "assistant/message", "data": object{"message": msg}}, 3)
			raw, err := json.Marshal(row)
			if err != nil || row == nil || row.FinalAnswer != tc.want || bytes.Contains(raw, []byte("private-block-id")) || bytes.Contains(raw, []byte("replayState")) {
				t.Fatal("wrong final answer marker or raw replay metadata forwarded")
			}
		})
	}
}

func TestTurnBoundaries(t *testing.T) {
	start := object{"seq": 4.0, "type": "turn/start", "data": object{"turn": 2.0}}
	for _, kind := range []string{"completed", "error", "aborted", "max-tokens", "blocked", ""} {
		end := object{"seq": 5.0, "type": "turn/end", "data": object{"turn": 2.0, "reason": object{"kind": kind}}}
		want := []TurnBoundary{{Seq: 4, Turn: 2, Start: true}, {Seq: 5, Turn: 2, Reason: kind, Completed: kind == "completed"}}
		var live []TurnBoundary
		stream := transcript{emit: func(e Event) { live = append(live, e.Turns...) }}
		initial := object{"type": "snapshot", "cursor": 4.0, "records": []any{object{"event": start}}}
		if err := stream.apply(delivery{item: initial}); err != nil {
			t.Fatal(err)
		}
		if err := stream.apply(delivery{item: object{"type": "event", "event": end}}); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(live, want) {
			t.Fatalf("%s live: %+v", kind, live)
		}
		history := transcript{}
		page, _, err := history.readPage(object{"records": []any{object{"event": start}, object{"event": end}}}, 5)
		if err != nil || !slices.Equal(page.Turns, want) {
			t.Fatalf("%s history: %+v %v", kind, page.Turns, err)
		}
	}
}
