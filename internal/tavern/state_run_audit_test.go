package tavern

import (
	"bytes"
	"fmt"
	"net/http"
	"slices"
	"testing"
)

func TestStateRunReceiptProjection(t *testing.T) {
	receipt := storyObject{
		"source": "private-call", "actor": "model", "accepted": true, "changed": true,
		"operation": storyObject{"op": "add", "why": "private-reason", "path": "/private-path", "value": "private-value"},
		"conflict":  storyObject{"actual": "private-actual", "expected": "private-expected"},
		"clamps":    []any{storyObject{"before": "private-before"}},
		"issues":    []any{storyObject{"code": "value_missing", "message": "private-detail"}, storyObject{"code": "private-code"}},
	}
	result := storyObject{"receipts": []any{storyObject{"accepted": false}}, "committed": false,
		"execution": storyObject{"receipts": []any{receipt}}}
	r := summarizeRun("state.tool", 1, 1, result)
	if r.Committed || r.Accepted != 1 || r.Rejected != 0 || r.Audit == nil || len(r.Audit.Receipts) != 1 {
		t.Fatal("execution summary mistaken for final adoption")
	}
	op := r.Audit.Receipts[0]
	if !op.Accepted || !op.Changed || op.Op != "add" || !op.Conflict || op.Clamps != 1 || !slices.Equal(op.Codes, []string{"value_missing", "other"}) || bytes.Contains(encoded(r), []byte("private-")) {
		t.Fatal("receipt projection lost facts or copied private values")
	}
	for _, kind := range []string{"director.secret_bind", "director.event", "other", "story.rules", "state.rules", "state.user"} {
		if summarizeRun(kind, 0, 1, storyObject{"receipts": []any{receipt}}).Audit != nil {
			t.Fatal("accepted a model receipt with unrelated provenance")
		}
	}
	result["execution"] = nil
	if r := summarizeRun("state.tool", 1, 1, result); r.Accepted+r.Rejected != 0 || r.Audit != nil {
		t.Fatal("null execution fell back to unrelated rows")
	}
	receipt["operation"] = storyObject{"op": "private-action"}
	receipt["status"] = "private-rule-status"
	receipt["actor"] = "rules"
	receipt["accepted"], receipt["changed"] = false, false
	receipt["issues"] = []any{storyObject{"code": "operations_limit"}}
	limit := storyObject{"actor": "rules", "operation": nil, "accepted": false, "changed": false, "skippedCount": 5, "issues": receipt["issues"]}
	r = summarizeRun("state.rules", 1, 1, storyObject{"receipts": []any{receipt, limit}})
	if r.Audit == nil || len(r.Audit.Receipts) != 2 || r.Audit.Receipts[0].Op != "other" || r.Audit.Receipts[1].Skipped != 5 || bytes.Contains(encoded(r), []byte("private-")) {
		t.Fatal("unrecognized operation or skip count lost its boundary")
	}
}

func TestStateRunAuditGeneration(t *testing.T) {
	l, card, id := directorLibrary(t, stateTurnCard, "")
	model := directorMain(t, func(w http.ResponseWriter, _ []Message) {
		const ops = `{"ops":[{"op":"add","path":"/day","from":4,"value":2,"why":"private-note"},{"op":"set","path":"/private-missing","value":1,"why":"private-why"}]}`
		fmt.Fprint(w, directMessage(stateWireCall("private-id", ops)))
	})
	if _, err := l.Generate(t.Context(), card, id, "go", model, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	reopened := &Library{dir: l.dir}
	defer reopened.Close()
	runs, err := reopened.AgentRuns(card, id)
	if err != nil || len(runs) != 2 || runs[0].Kind != "state.rules" || runs[1].Kind != "state.tool" || !runs[1].Committed ||
		runs[1].Accepted != 1 || runs[1].Rejected != 1 || bytes.Contains(encoded(runs), []byte("private-")) {
		t.Fatal("missing committed receipts", err)
	}
	if runs[0].Audit == nil || len(runs[0].Audit.Receipts) != 2 || runs[0].Audit.Receipts[0].Status != "matched" ||
		runs[0].Audit.Receipts[0].ActionAccepted == nil || !*runs[0].Audit.Receipts[0].ActionAccepted {
		t.Fatal("missing rule judgment")
	}
	if runs[1].Audit == nil || len(runs[1].Audit.Receipts) != 2 {
		t.Fatal("missing tool receipt")
	}
	ops := runs[1].Audit.Receipts
	if !ops[0].Conflict || !ops[0].Changed || ops[0].Actor != "model" || ops[1].Accepted || !slices.Equal(ops[1].Codes, []string{"unknown_path"}) {
		t.Fatal("incorrect receipt order or status")
	}
	path, _ := l.path(card, id)
	doc, err := readTree(path)
	if err != nil || bytes.Contains(encoded(doc[0].Runs), []byte("private-")) {
		t.Fatal("copied arguments into the run log")
	}
	data, err := reopened.Export(card, id)
	if err != nil || bytes.Contains(data, []byte(`"audit":`)) {
		t.Fatal("private receipt list exported", err)
	}
	deleted, err := reopened.DeleteFrom(card, id, 3)
	if err != nil {
		t.Fatal(err)
	}
	if rows, err := reopened.AgentRuns(card, id); err != nil || len(rows) != 2 || rows[0].Audit != nil || rows[1].Audit != nil {
		t.Fatal("deleted node retained details", err)
	}
	if _, err := reopened.UndoDeleteFrom(card, id, deleted.Token); err != nil {
		t.Fatal(err)
	}
	if rows, err := reopened.AgentRuns(card, id); err != nil || rows[0].Audit == nil || rows[1].Audit == nil {
		t.Fatal("undo failed to restore receipt access", err)
	}
}

func TestStateRunAuditProtection(t *testing.T) {
	l, card, id := directorLibrary(t, counterCard, "")
	v := stateRead(t, l, card, id)
	if edit, err := l.SetStateValue(card, id, v.Revision, "/count", "9"); err != nil || !edit.Applied {
		t.Fatal("state edit failed", err)
	}
	read := func(want bool) {
		t.Helper()
		runs, err := l.AgentRuns(card, id)
		if err != nil || len(runs) != 1 || (runs[0].Audit != nil) != want || runs[0].Kind != "state.user" || runs[0].Accepted == 0 {
			t.Fatal("lost summary or violated policy", err)
		}
		if want {
			ops := runs[0].Audit.Receipts
			if len(ops) != 2 || ops[0].Actor != "user" || ops[0].Clamps == 0 || !ops[1].ConsumedOnce {
				t.Fatal("missing clamp or once judgment")
			}
		}
	}
	read(true)
	scope := PackTarget{Kind: "global"}
	binding := addBound(t, l, scope, turnStoryPack(t, l, "guard", "one", `{"director":{"secretSlots":{}}}`))
	read(false)
	editBound(t, l, scope, PackEdit{Kind: "remove", BindingID: binding})
	read(true)
	path, _ := l.path(card, id)
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	doc[1].ProtectedState = true
	if err := save(path+".tree", encoded(doc)); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Change(card, id, 2, "select", ""); err != nil {
		t.Fatal(err)
	}
	read(false)
}
