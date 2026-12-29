package dsh

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestRunPulseWeight(t *testing.T) {
	for input, want := range map[string]int64{"你好世界": 24, "hello world": 30, "  \n\t": 0, "改 main.dart": 33, "カ한𠀀　": 18} {
		if got := outputWeight(input); got != want {
			t.Fatalf("weight %d, want %d", got, want)
		}
	}
	usage := object{"type": "usage", "usage": object{"outputTokens": float64(60)}}
	var d draft
	if d.pulse(usage) != nil {
		t.Fatal("calibrating an empty attempt")
	}
	d.pulse(object{"type": "text-delta", "text": strings.Repeat("a", 200)})
	if v := d.pulse(usage); v == nil || v.Scale != 1 {
		t.Fatal("did not calibrate complete attempt")
	}
	d.partial = true
	if d.pulse(usage) != nil {
		t.Fatal("calibrating a restored fragment")
	}
}

func TestRunPulseProjection(t *testing.T) {
	var events []Event
	chat := transcript{emit: func(e Event) { events = append(events, e) }}
	for _, wire := range []string{
		`{"type":"snapshot","cursor":2,"records":[{"event":{"seq":1,"type":"turn/start"}},{"event":{"seq":2,"type":"compaction/start"}}],"assistantStream":{"revision":0}}`,
		`{"type":"event","event":{"seq":3,"type":"compaction/end"}}`,
		`{"type":"assistant-stream","frame":{"revision":1,"type":"start","attemptId":"a"}}`,
		`{"type":"assistant-stream","frame":{"revision":2,"type":"chunk","attemptId":"a","chunk":{"type":"tool-call-delta","name":"private","argumentsDelta":"private"}}}`,
		`{"type":"assistant-stream","frame":{"revision":3,"type":"chunk","attemptId":"a","chunk":{"type":"reasoning-delta","text":"你好"}}}`,
		`{"type":"assistant-stream","frame":{"revision":4,"type":"chunk","attemptId":"a","chunk":{"type":"text-delta","text":"abc"}}}`,
		`{"type":"event","event":{"seq":4,"type":"llm/retry"}}`,
	} {
		var item object
		if err := json.Unmarshal([]byte(wire), &item); err != nil {
			t.Fatal(err)
		}
		if err := chat.apply(delivery{item: item}); err != nil {
			t.Fatal(err)
		}
	}
	if len(events) != 6 || !events[0].Compacting || events[1].Type != "pulse" || events[1].Compacting {
		t.Fatal("compaction not restored and cleared")
	}
	for i, want := range []runPulse{{Kind: "tool", Units: 21}, {Kind: "thinking", Units: 12}, {Kind: "writing", Units: 9}, {Kind: "retry"}} {
		p := events[i+2].Pulse
		if p == nil || *p != want {
			t.Fatalf("wrong pulse %d", i)
		}
	}
	raw, err := json.Marshal(events)
	if err != nil || bytes.Contains(raw, []byte("private")) || events[2].Message != nil {
		t.Fatal("tool details escaped")
	}
}
