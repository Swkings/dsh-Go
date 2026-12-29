package desktop

import (
	"reflect"
	"strings"
	"testing"
)

func TestAgentTaskDetails(t *testing.T) {
	type event = map[string]any
	safe, err := savedTaskDetails("subagent-history", event{"events": []any{
		event{"type": "assistant.message", "blocks": []any{event{"type": "reasoning", "text": "omit"}, event{"type": "text", "text": "answer"}}},
		event{"type": "tool.call", "name": "Read", "argsJson": "omit"},
		event{"type": "permission.request", "request": event{"id": "omit"}},
		event{"type": "user.message", "text": "password=omit"},
	}, "nextPage": 2, "sourceCursor": "omit"})
	expected := event{"nextPage": 2, "hasEarlier": false, "omitted": true, "messages": []map[string]string{{"role": "assistant", "text": "answer"}, {"role": "tool", "text": "Read"}, {"role": "request"}}}
	if err != nil || !reflect.DeepEqual(safe, expected) {
		t.Fatal("leaked action context or lost paging", err)
	}
	tail := strings.Repeat("🎧", 32768)
	output, err := savedTaskDetails("task-output", event{"text": "earlier" + tail + "<dsh-note>omit</dsh-note>"})
	if err != nil || output["text"] != tail {
		t.Fatal("wrong UTF-16 tail", err)
	}
	hidden, err := savedTaskDetails("task-output", event{"text": "password=omit" + tail})
	if err != nil || hidden["text"] != nil || hidden["omitted"] != true {
		t.Fatal("unmasked output", err)
	}
}
