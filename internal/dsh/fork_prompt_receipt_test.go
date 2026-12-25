package dsh

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

func TestForkPromptReceipt(t *testing.T) {
	record := func(seq int, kind string, data object) object {
		return object{"event": object{"seq": float64(seq), "type": kind, "data": data}}
	}
	marker := func(seq int) object { return record(seq, "session/end-seed", object{"inherited": true}) }
	restore := func(seq int) object { return record(seq, "session/end-seed", object{}) }
	prompt := func(seq int, source object) object {
		return record(seq, "user/message", object{"role": "user", "source": source, "content": []any{}})
	}
	own := func(seq int) object { return prompt(seq, object{"kind": "user"}) }
	for _, tc := range []struct {
		name         string
		records      []any
		cursor, want int64
		waiting      bool
	}{
		{"nested", []any{marker(1), own(2), marker(9), prompt(10, object{"kind": "user", "principal": nil}), prompt(11, object{"kind": "schedule"}), own(12), own(13)}, 13, 12, false},
		{"restored", []any{marker(4), own(5), restore(6), own(7)}, 7, 5, false},
		{"untagged restart", []any{restore(6), own(7)}, 7, -1, false},
		{"waiting", []any{own(3), marker(4)}, 4, -1, true},
		{"no marker", []any{own(4)}, 4, -1, false},
		{"gap before", []any{marker(4), own(6)}, 6, -1, false},
		{"gap after", []any{marker(4), own(5), own(7)}, 7, -1, false},
		{"truncated", []any{marker(4), own(5)}, 6, -1, false},
		{"out of order", []any{own(5), marker(4), own(5)}, 5, -1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, waiting := forkPromptTail(tc.records, tc.cursor)
			if waiting != tc.waiting || got == nil && tc.want >= 0 || got != nil && *got != tc.want {
				t.Fatal("unsafe fork receipt")
			}
		})
	}
	var receipts []int64
	chat := transcript{emit: func(e Event) {
		if e.OwnForkPrompt != nil {
			receipts = append(receipts, *e.OwnForkPrompt)
			data, _ := json.Marshal(e)
			var visible Event
			if err := json.Unmarshal(data, &visible); err != nil || visible.OwnForkPrompt != nil {
				t.Fatal("private receipt crossed the UI boundary")
			}
		}
	}}
	if err := chat.snapshot(object{"cursor": float64(4), "records": []any{marker(4)}}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []object{prompt(5, object{"kind": "user", "principal": object{}}), own(6), own(7)} {
		row["type"] = "event"
		if err := chat.apply(delivery{item: row}); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(receipts, []int64{6}) {
		t.Fatal("a delegated or later prompt was bound")
	}
	if err := chat.apply(delivery{item: object{"type": "event", "event": own(9)["event"]}}); !errors.Is(err, errGap) {
		t.Fatal("missing event gap was accepted")
	}
}
