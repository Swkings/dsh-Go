package dsh

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestTranscript(t *testing.T) {
	var events []Event
	chat := transcript{emit: func(e Event) { events = append(events, e) }}
	apply := func(wire string) error {
		t.Helper()
		var item object
		if err := json.Unmarshal([]byte(wire), &item); err != nil {
			t.Fatal(err)
		}
		return chat.apply(delivery{item: item})
	}
	if err := apply(`{"type":"event","event":{"seq":0}}`); !errors.Is(err, errGap) {
		t.Fatal("accepted a generation without snapshot")
	}
	if err := apply(`{"type":"snapshot","cursor":12,"hasMore":true,"records":[
        {"event":{"seq":10,"type":"turn/start"}},
        {"event":{"seq":11,"type":"user/message","data":{"source":{"kind":"runtime-context"},"content":[{"type":"text","text":"hidden"}]}}},
        {"event":{"seq":12,"type":"user/message","data":{"source":{"kind":"user","rpcId":"stable"},"content":[{"type":"text","text":"hello"}]}}}
    ],"assistantStream":{"revision":7,"activeAttempt":{"attemptId":"attempt","stream":[
        {"type":"reasoning-chunks","texts":["thinking"]},{"type":"text-chunks","texts":["he","ll"]}
    ]}}}`); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || len(events[0].Messages) != 1 || events[0].Messages[0].RequestID != "stable" ||
		!events[0].Running || events[0].BeforeSeq != 10 || !events[0].HasMore {
		t.Fatal("snapshot lost prompt identity or pagination")
	}
	if draft := events[1].Message; draft.Text != "hell" || draft.Reasoning != "thinking" {
		t.Fatal("compact stream not restored")
	}
	if err := apply(`{"type":"assistant-stream","frame":{"type":"chunk","attemptId":"attempt","revision":8,"chunk":{"type":"text-delta","text":"o"}}}`); err != nil {
		t.Fatal(err)
	}
	if events[2].Message.Text != "hello" || events[1].Message.Text != "hell" {
		t.Fatal("draft not immutable")
	}
	msg := `{"type":"event","event":{"seq":13,"type":"assistant/message","data":{"message":{"content":[{"type":"text","text":"hello"}]}}}}`
	for range 2 {
		if err := apply(msg); err != nil {
			t.Fatal(err)
		}
	}
	if len(events) != 4 || events[3].Type != "append" || events[3].Message.Text != "hello" {
		t.Fatal("committed twice")
	}
	if err := apply(`{"type":"event","event":{"seq":15,"type":"turn/end"}}`); !errors.Is(err, errGap) {
		t.Fatal("durable gap accepted")
	}
	if err := apply(`{"type":"assistant-stream","frame":{"type":"chunk","attemptId":"attempt","revision":10}}`); !errors.Is(err, errGap) {
		t.Fatal("revision gap accepted")
	}
}
