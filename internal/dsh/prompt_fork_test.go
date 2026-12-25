package dsh

import (
	"errors"
	"testing"
)

func TestPromptCut(t *testing.T) {
	for _, tc := range []struct {
		name  string
		first int64
		kinds []string
		want  int64
	}{
		{"first", 2, []string{"session/config", "turn/start", "step/start", "agent/inbox/spliced", "system/message", "system/message", "user/message"}, 2},
		{"later", 14, []string{"turn/end", "turn/start", "step/start", "agent/inbox/spliced", "system/message", "user/message"}, 14},
		{"steer", 21, []string{"step/end", "step/start", "agent/inbox/spliced", "user/message"}, 21},
		{"missing prefix", 11, []string{"turn/start", "user/message"}, 0},
		{"gap", 11, []string{"turn/end", "", "user/message"}, 0},
		{"injected", 5, []string{"turn/end", "reminder"}, 0},
		{"assistant", 5, []string{"user/message", "assistant/message"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var rows []any
			for i, kind := range tc.kinds {
				if kind == "" {
					continue
				}
				source := "user"
				if kind == "reminder" {
					kind, source = "user/message", "reminder"
				}
				rows = append(rows, object{"event": object{"seq": float64(tc.first) + float64(i), "type": kind, "data": object{"source": object{"kind": source}}}})
			}
			got, err := promptCut(rows, tc.first+int64(len(tc.kinds))-1)
			if got != tc.want || (tc.want == 0) != errors.Is(err, errPromptCut) {
				t.Fatal(got, err)
			}
		})
	}
}
