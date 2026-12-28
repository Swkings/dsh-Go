package tavern

import (
	"bytes"
	"os"
	"slices"
	"testing"
)

func TestAgentRunSummary(t *testing.T) {
	l, card, chat := searchChat(t, deleteHistory)
	path, _ := l.path(card, chat.ID)
	if runs, err := l.AgentRuns(card, chat.ID); err != nil || runs == nil || len(runs) != 0 {
		t.Fatal("new chat must have an empty history", err)
	}
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	result := storyObject{
		"changes": []any{storyObject{"path": "/private", "new": "omitted"}},
		"issues":  []any{"omitted"}, "effects": []any{"omitted"},
		"receipts": []any{storyObject{"accepted": true}, storyObject{"accepted": false}, "omitted"},
	}
	for i := range 101 {
		doc[0].Runs = append(doc[0].Runs, summarizeRun("omitted", int64(i), 3, result))
	}
	doc[0].Runs = append(doc[0].Runs, summarizeRun("state.terminal", 100, 0, storyObject{"committed": false}))
	raw := encoded(doc)
	if bytes.Contains(raw, []byte("omitted")) || bytes.Contains(raw, []byte("/private")) {
		t.Fatal("audit serialized private data")
	}
	if err = save(path+".tree", raw); err != nil {
		t.Fatal(err)
	}
	read := func() []AgentRun {
		t.Helper()
		runs, err := l.AgentRuns(card, chat.ID)
		if err != nil || len(runs) != 100 || runs[99].At != 2 || runs[0].Kind != "state.terminal" || runs[0].Committed || runs[0].Current {
			t.Fatal("wrong presentation order or window", err)
		}
		return runs
	}
	runs := read()
	if runs[1] != (AgentRun{Kind: "other", At: 100, Node: 3, Current: true, Committed: true, Issues: 1, Changes: 1, Effects: 1, Accepted: 1, Rejected: 1}) {
		t.Fatal("wrong active node summary")
	}
	if stored, err := os.ReadFile(path + ".tree"); err != nil || !bytes.Equal(stored, raw) {
		t.Fatal("reading the history must not rewrite the tree", err)
	}
	deletion, err := l.DeleteFrom(card, chat.ID, 3)
	if err != nil {
		t.Fatal(err)
	}
	if row := read()[1]; row.Node != 0 || row.Current {
		t.Fatal("deleted anchor was assigned to another node")
	}
	if _, err = l.UndoDeleteFrom(card, chat.ID, deletion.Token); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(read(), runs) {
		t.Fatal("undo failed to restore physical anchor")
	}
}
