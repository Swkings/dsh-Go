package tavern

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Check actual storage order and physical anchors even when a different
// branch is selected. The public view sorts and masks deleted nodes.
func checkStateRuns(t *testing.T, l *Library, card, id string, want ...AgentRun) {
	t.Helper()
	path, err := l.path(card, id)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range tr[1:] {
		if len(n.Runs) != 0 {
			t.Fatal("run copied to message")
		}
	}
	var got []AgentRun
	for _, r := range tr[0].Runs {
		if !strings.HasPrefix(r.Kind, "state.") && r.Kind != "story.rules" {
			continue
		}
		if r.At <= 0 {
			t.Fatal("missing timestamp")
		}
		r.At = 0
		r.Audit = nil // This helper compares the summary, not individual receipts.
		got = append(got, r)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestStateRunsEdit(t *testing.T) {
	l, card, id := directorLibrary(t, counterCard, "")
	v := stateRead(t, l, card, id)
	edit := func(path string, value string, applied bool) {
		t.Helper()
		result, err := l.SetStateValue(card, id, v.Revision, path, value)
		if err != nil || result.Applied != applied {
			t.Fatal(result.Applied, err)
		}
		v = result.Snapshot
	}
	edit("/twice", "5", false)
	checkStateRuns(t, l, card, id)
	edit("/count", "4", true)
	edit("/count", "4", true)
	if _, err := l.Change(card, id, 2, "select", ""); err != nil {
		t.Fatal(err)
	}
	checkStateRuns(t, l, card, id,
		AgentRun{Kind: "state.user", Node: 1, Committed: true, Changes: 2, Effects: 2, Accepted: 2},
		AgentRun{Kind: "state.user", Node: 1, Committed: true, Accepted: 2})

	l, card, id = directorLibrary(t, `{"name":"Guide","first_mes":"intro"}`, "")
	v = stateRead(t, l, card, id)
	edit("/local", "1", true)
	checkStateRuns(t, l, card, id, AgentRun{Kind: "state.user", Node: 1, Committed: true, Changes: 1, Accepted: 1})
}

func TestStateRunsCallsAndRules(t *testing.T) {
	l, card, id := directorLibrary(t, stateTurnCard, "")
	if _, err := l.SetDirector(card, id, true, 10); err != nil {
		t.Fatal(err)
	}
	model := directorMain(t, func(w http.ResponseWriter, _ []Message) {
		const ops = `{"ops":[{"op":"add","path":"/day","value":2,"why":"sail"},{"op":"set","path":"/missing","value":4,"why":"bad"}]}`
		w.Header().Set("Content-Type", "text/event-stream")
		first := `{"index":0,` + stateWireCall("call", ops[:12])[1:]
		last := fmt.Sprintf(`{"index":0,"function":{"arguments":%q}}`, ops[12:])
		bad := `{"index":1,` + stateWireCall("bad", "{")[1:]
		fmt.Fprint(w, directEvent(first, "null"), directEvent(last+","+bad+",{}", `"tool_calls"`), "data: [DONE]\n\n")
	})
	if _, err := l.Generate(t.Context(), card, id, "sail", model, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	v := stateRead(t, l, card, id)
	if !stateEqual(v.Values, storyObject{"day": 4}) || len(v.Issues) != 3 {
		t.Fatal("tool, rule or panel diagnostics changed", v.Values, len(v.Issues))
	}
	want := []AgentRun{
		{Kind: "state.tool", Node: 3, Committed: true, Accepted: 1, Rejected: 1},
		{Kind: "state.tool", Node: 3, Issues: 1},
		{Kind: "state.tool_batch", Node: 3, Issues: 1},
		{Kind: "state.rules", Node: 3, Committed: true, Changes: 1, Issues: 1, Accepted: 2},
		{Kind: "story.rules", Node: 3, Committed: true, Changes: 7, Effects: 1},
	}
	checkStateRuns(t, l, card, id, want...)
	if _, err := l.Regenerate(t.Context(), card, id, 3, storyModel(t, "stop"), Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	want = append(want,
		AgentRun{Kind: "state.rules", Node: 4, Committed: true, Changes: 1, Accepted: 2},
		AgentRun{Kind: "story.rules", Node: 4, Committed: true, Changes: 7})
	deletion, err := l.DeleteFrom(card, id, 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.UndoDeleteFrom(card, id, deletion.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := l.ContinueReply(t.Context(), card, id, 3, storyModel(t, "stop"), Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	want = append(want,
		AgentRun{Kind: "state.rules", Node: 3, Committed: true, Changes: 1, Accepted: 2},
		AgentRun{Kind: "story.rules", Node: 3, Committed: true, Changes: 2})
	checkStateRuns(t, l, card, id, want...)
}

func TestStateRunsAbnormalTerminalAndDisabled(t *testing.T) {
	l, card, id := directorLibrary(t, stateTurnCard, "")
	model := directorMain(t, func(w http.ResponseWriter, _ []Message) {
		raw := directMessage(stateWireCall("tool", stateWireArgs))
		fmt.Fprint(w, strings.Replace(raw, `"finish_reason":"tool_calls"`, `"finish_reason":"length"`, 1))
	})
	send := func(channel Channel) {
		t.Helper()
		if _, err := l.Generate(t.Context(), card, id, "go", channel, Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
	}
	send(model)
	send(storyModel(t, "length"))
	if _, err := l.SetStateEnabled(card, id, stateRead(t, l, card, id).Revision, false); err != nil {
		t.Fatal(err)
	}
	send(model)
	send(storyModel(t, "stop"))
	checkStateRuns(t, l, card, id, AgentRun{Kind: "state.tool", Node: 3, Issues: 1})
}

func TestStateRunsInvalidStory(t *testing.T) {
	history := "{}\n" + `{"mes":"hi","extra":{"dshgo":{"tavernState":{"dshgoStoryRuntime":null}}}}`
	l, card, id := directorLibrary(t, storyCard, history)
	if _, err := l.SetDirector(card, id, true, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Generate(t.Context(), card, id, "go", storyModel(t, "stop"), Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	checkStateRuns(t, l, card, id, AgentRun{Kind: "story.rules", Node: 3, Issues: 1})

	history = "{}\n" + `{"mes":"hi","extra":{"dshgo":{"tavernState":{"messageVariables":{"dshgo":{"day":"wrong"}}}}}}`
	l, card, id = directorLibrary(t, stateTurnCard, history)
	if _, err := l.SetDirector(card, id, true, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Generate(t.Context(), card, id, "go", storyModel(t, "stop"), Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	checkStateRuns(t, l, card, id, AgentRun{Kind: "state.rules", Node: 3, Issues: 1, Rejected: 1},
		AgentRun{Kind: "story.rules", Node: 3, Issues: 1})
}

func TestStateRunsLimitAndCancelledCommit(t *testing.T) {
	l, card, id := directorLibrary(t, stateTurnCard, "")
	run, err := l.beginModelTurn(card, id)
	if err != nil {
		t.Fatal(err)
	}
	defer run.end()
	p, err := run.prepareState("normal")
	if err != nil || p == nil {
		t.Fatal(err)
	}
	p.offerTool(false)
	calls := p.authorize(map[string]any{}, false, nil)
	var rows []string
	for i := range 65 {
		rows = append(rows, stateWireCall(fmt.Sprint(i), stateWireArgs))
	}
	calls.observe([]byte(directMessage(strings.Join(rows, ","))), false)
	if err := p.settle(run.t, run.parent, true); err != nil {
		t.Fatal(err)
	}
	runs := run.t[0].Runs
	if len(runs) != 66 || runs[64].Kind != "state.tool_batch" || runs[64].Issues != 1 || runs[65].Kind != "state.rules" {
		t.Fatal("wrong response-level diagnostic")
	}
	for _, r := range runs[:64] {
		if r.Kind != "state.tool" || r.Committed || r.Issues != 1 {
			t.Fatal(r)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := run.commit(ctx, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	checkStateRuns(t, l, card, id)
}
