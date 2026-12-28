package tavern

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const stateWireArgs = `{"ops":[{"op":"set","path":"/clock","value":9007199254740993,"why":"dawn"}]}`

func stateWireCall(id, args string) string {
	return fmt.Sprintf(`{"id":%q,"type":"function","function":{"name":"update_state","arguments":%s}}`, id, encoded(args))
}

func stateWireFrame(calls, finish string) []byte {
	return []byte(`{"choices":[{"delta":{"content":"正文","tool_calls":[` + calls + `]},"finish_reason":` + finish + `}]}`)
}

func checkStateWireIssue(t *testing.T, batch stateBatch, code string) {
	t.Helper()
	if batch.ops != nil || len(batch.issues) == 0 || batch.issues[0].(storyObject)["code"] != code || strings.Contains(string(encoded(batch.issues)), "DO_NOT_COPY") {
		t.Fatal("expected refused call", code, batch.issues)
	}
}

func TestStateToolWireMessage(t *testing.T) {
	for _, raw := range []string{
		`{"choices":[{"message":{"content":"update_state"},"finish_reason":"stop"}]}`,
		`{"choices":[{"message":{"tool_calls":null},"finish_reason":"stop"}]}`,
		directMessage(""),
	} {
		var calls stateToolCalls
		calls.observe([]byte(raw), false)
		if len(calls.batches()) != 0 {
			t.Fatal("executed text without a call")
		}
	}
	call := stateWireCall("dup", stateWireArgs)
	var calls stateToolCalls
	calls.observe([]byte(directMessage(strings.Join([]string{call, stateWireCall("bad", `{"ops":[`), call, stateWireCall("ok", stateWireArgs)}, ","))), false)
	got := calls.batches()
	if len(got) != 4 || got[3].source != "tool:3:ok" || len(got[3].issues) != 0 ||
		len(got[3].ops) != 1 || got[3].ops[0].(storyObject)["value"] != json.Number("9007199254740993") {
		t.Fatal("independent call lost")
	}
	checkStateWireIssue(t, got[0], "duplicate_id")
	checkStateWireIssue(t, got[1], "invalid_arguments_json")
	checkStateWireIssue(t, got[2], "duplicate_id")
}

func TestStateToolWireInterleaved(t *testing.T) {
	var calls stateToolCalls
	calls.observe(stateWireFrame(`{"index":9,"id":"b","type":"function","function":{"name":"update_state","arguments":"{\"ops\":[{\"why\":\"\ud83d"}}`, "null"), true)
	calls.observe(stateWireFrame(`{"index":2,"function":{"arguments":"{\"ops\":["}},{"index":9,"function":{"arguments":""}}`, "null"), true)
	calls.observe(stateWireFrame(`{"index":9,"id":"b","function":{"name":"update_state","arguments":"\udc0b\"}]}" }},{"index":2,"id":"a","type":"function","function":{"name":"update_state","arguments":"]}"}}`, `"stop"`), true)
	calls.observe([]byte(`{"choices":[],"usage":{}}`), true)
	got := calls.batches()
	if len(got) != 2 || got[0].source != "tool:2:a" || got[0].ops == nil || len(got[0].ops) != 0 ||
		got[1].source != "tool:9:b" || len(got[1].ops) != 1 || got[1].ops[0].(storyObject)["why"] != "🐋" {
		t.Fatal("fragment order or surrogate pair lost", got)
	}
}

func TestStateToolWireReject(t *testing.T) {
	call := stateWireCall("one", stateWireArgs)
	for _, tc := range []struct{ raw, code string }{
		{`null`, "invalid_tool_call"},
		{strings.Replace(call, `"id":"one",`, "", 1), "invalid-tool-identity"},
		{strings.Replace(call, `"type":"function"`, `"type":"other"`, 1), "invalid-tool-identity"},
		{strings.Replace(call, `"update_state"`, `"DO_NOT_COPY"`, 1), "unknown-state-tool"},
		{strings.Replace(call, `"name":`, `"DO_NOT_COPY":1,"name":`, 1), "unsupported-tool-envelope"},
		{`{"index":0,` + call[1:], "unsupported-tool-envelope"},
		{strings.Replace(call, string(encoded(stateWireArgs)), stateWireArgs, 1), "invalid_field_type"},
		{stateWireCall("one", `{"ops":[]} {}`), "invalid_arguments_json"},
		{stateWireCall("one", `{"ops":"DO_NOT_COPY"}`), "tool-parameters"},
		{stateWireCall("one", `{"ops":[],"DO_NOT_COPY":false}`), "tool-parameters"},
		{stateWireCall("one", `{"ops":null}`), "tool-parameters"},
		{stateWireCall("one", `{"ops":[],"ops":[]}`), "tool-parameters"},
		{stateWireCall("one", `{"ops":[1e9999]}`), "invalid_arguments_value"},
		{stateWireCall("one", `null`), "arguments_not_object"},
		{stateWireCall("one", `[{"DO_NOT_COPY":"private"}]`), "arguments_not_object"},
	} {
		var calls stateToolCalls
		calls.observe([]byte(directMessage(tc.raw)), false)
		got := calls.batches()
		if len(got) != 1 {
			t.Fatal(tc.code, got)
		}
		checkStateWireIssue(t, got[0], tc.code)
	}
	head := `{"index":0,` + call[1:]
	for _, finish := range []string{"null", `"length"`, `"content_filter"`} {
		var calls stateToolCalls
		calls.observe(stateWireFrame(head, finish), true)
		checkStateWireIssue(t, calls.batches()[0], "terminal-not-normal")
	}
	for _, tail := range []string{`{"index":0,"id":"other"}`, `{"index":0,"type":"custom"}`, `{"index":0,"function":{"name":"DO_NOT_COPY"}}`} {
		var calls stateToolCalls
		calls.observe(stateWireFrame(head, "null"), true)
		calls.observe(stateWireFrame(tail, `"tool_calls"`), true)
		checkStateWireIssue(t, calls.batches()[0], "conflicting_metadata")
	}
}

func TestStateToolWireInvalidFrame(t *testing.T) {
	call := `{"index":1,` + stateWireCall("ok", stateWireArgs)[1:]
	for _, bad := range []string{`{}`, `{"index":-1}`, `{"index":0.5}`, `{"index":"1"}`} {
		var calls stateToolCalls
		calls.observe(stateWireFrame(bad+","+call, `"stop"`), true)
		got := calls.batches()
		if len(got) != 2 || got[1].source != "tool:1:ok" || len(got[1].ops) != 1 {
			t.Fatal("bad index contaminated another call")
		}
		checkStateWireIssue(t, got[0], "invalid_index")
	}
	var late stateToolCalls
	late.observe(stateWireFrame(call, `"stop"`), true)
	late.observe(stateWireFrame(`{"index":1,"function":{"arguments":" "}}`, "null"), true)
	checkStateWireIssue(t, late.batches()[0], "terminal-not-normal")

	var interrupted stateToolCalls
	interrupted.observe(stateWireFrame(call, "null"), true)
	interrupted.observe([]byte(`{"error":{"message":"DO_NOT_COPY"}}`), true)
	interrupted.observe(stateWireFrame("", `"stop"`), true)
	checkStateWireIssue(t, interrupted.batches()[0], "invalid_tool_response")
}

func TestStateToolWireLimits(t *testing.T) {
	rows := make([]string, 65)
	for i := range rows {
		rows[i] = stateWireCall(fmt.Sprint(i), stateWireArgs)
	}
	var exact, over stateToolCalls
	exact.observe([]byte(directMessage(strings.Join(rows[:64], ","))), false)
	over.observe([]byte(directMessage(strings.Join(rows, ","))), false)
	if len(exact.batches()) != 64 || len(over.batches()) != 64 || len(exact.batches()[63].ops) != 1 {
		t.Fatal("wrong call limit")
	}
	for _, batch := range over.batches() {
		checkStateWireIssue(t, batch, "tool_call_limit")
	}

	// Count the decoded UTF-8 arguments of all indexes, including a fragment
	// without a valid index. A prefix accepted before overflow cannot execute.
	padded := strings.Replace(stateWireArgs, "dawn", "中文", 1)
	padded += strings.Repeat(" ", (1<<20)-len(padded)-len(stateWireArgs))
	both := `{"index":0,` + stateWireCall("a", stateWireArgs)[1:] + `,{"index":2,` + stateWireCall("b", padded)[1:]
	var budget stateToolCalls
	budget.observe(stateWireFrame(both, `"stop"`), true)
	got := budget.batches()
	if len(got) != 2 || len(got[0].ops) != 1 || len(got[1].ops) != 1 {
		t.Fatal("rejected exact argument budget")
	}
	for _, tail := range []string{`{"index":2,"function":{"arguments":" "}}`, `{"function":{"arguments":" "}}`} {
		var calls stateToolCalls
		calls.observe(stateWireFrame(both, "null"), true)
		calls.observe(stateWireFrame(tail, `"stop"`), true)
		for _, batch := range calls.batches() {
			checkStateWireIssue(t, batch, "tool_arguments_limit")
		}
	}
}
