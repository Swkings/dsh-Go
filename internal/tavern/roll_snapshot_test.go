package tavern

import (
	"fmt"
	"strings"
	"testing"
)

func rollFrame(message string) []byte {
	return []byte(`{"choices":[{"finish_reason":"tool_calls","message":` + message + `}]}`)
}

func rollCall(id, args string) string {
	return strings.Replace(stateWireCall(id, args), "update_state", "roll", 1)
}

func TestRollReplaySnapshot(t *testing.T) {
	calls := stateToolCalls{snapshot: &rollSnapshot{}}
	calls.observe([]byte(`{"choices":[{"delta":{"role":"assistant","content":"A","reasoning_content":null,"tool_calls":[{"id":"a","index":5,"type":"function","function":{"name":"roll","arguments":"{\"dice\":"}}]}}]}`), true)
	calls.observe([]byte(`{"choices":[{"delta":{"content":"B","tool_calls":[{"index":5,"function":{"arguments":"\"d6\"}"}}]},"finish_reason":"tool_calls"}]}`), true)
	if !calls.snapshot.seen {
		t.Fatal("missed roll")
	}
	wire, batch, err := calls.replay(3, "AB")
	if err != nil || len(batch) != 1 || batch[0].index != 5 || batch[0].args != `{"dice":"d6"}` {
		t.Fatal("stream not replayable", err)
	}
	expected := `{"role":"assistant","content":"AB","reasoning_content":null,"tool_calls":[` + rollCall("a", batch[0].args) + `]}`
	if !stateEqual(storyJSON(encoded(wire)), storyJSON([]byte(expected))) {
		t.Fatal("changed streamed envelope")
	}
	if _, _, err = calls.replay(4, "AB"); err != errRollBudget {
		t.Fatal("fourth call allowed")
	}
}

func TestRollReplayRejectsWholeBatch(t *testing.T) {
	die := rollCall("a", `{"dice":"d6"}`)
	for _, message := range []string{
		`{"tool_calls":[` + die + `]}`,
		`{"role":"user","tool_calls":[` + die + `]}`,
		`{"role":"assistant","unsupported":true,"tool_calls":[` + die + `]}`,
		`{"role":"assistant","tool_calls":[` + die + "," + stateWireCall("a", "{}") + `]}`,
		`{"role":"assistant","tool_calls":[` + die + `,{"id":"b","type":"function","function":{"name":"other"}}]}`,
		`{"role":"assistant","tool_calls":[` + die + `,{"id":"b","type":"function","function":{"name":"other","arguments":{}}}]}`,
	} {
		s := stateToolCalls{snapshot: &rollSnapshot{}}
		s.observe(rollFrame(message), false)
		if !s.snapshot.seen {
			t.Fatal("missing roll flag")
		}
		if _, _, err := s.replay(1, ""); err != errRollProtocol {
			t.Fatal("incomplete batch accepted", err)
		}
	}
	for _, body := range []string{strings.Repeat(die+",", 64) + die, rollCall("a", strings.Repeat("x", stateToolArgumentLimit+1))} {
		s := stateToolCalls{snapshot: &rollSnapshot{}}
		s.observe(rollFrame(fmt.Sprintf(`{"role":"assistant","tool_calls":[%s]}`, body)), false)
		if _, _, err := s.replay(1, ""); err != errRollProtocol {
			t.Fatal("ignored shared input limit")
		}
	}
}
