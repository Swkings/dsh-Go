package dsh

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestApprovalSnapshotAndReusedToolIDs(t *testing.T) {
	var approvals []Event
	state := transcript{emit: func(e Event) {
		if e.Type == "approval" {
			approvals = append(approvals, e)
		}
	}}
	apply := func(d delivery) {
		t.Helper()
		if err := state.apply(d); err != nil {
			t.Fatal(err)
		}
	}
	call := func(seq float64, path string) object {
		return object{"seq": seq, "type": "tool/call", "data": object{"callId": "reused", "name": "write", "arguments": object{"file_path": path, "description": "create file", "content": "unrelated body"}}}
	}
	result := func(seq, origin float64) object {
		return object{"seq": seq, "type": "tool/result", "sourceEventSeqs": []any{origin}, "data": object{"message": object{"toolCallId": "reused"}}}
	}
	request := Event{Type: "approval", EventID: "one", CallID: "reused", ToolName: "write"}
	apply(delivery{host: &request})
	if approvals[0].Approval != nil {
		t.Fatal("attached unobserved call")
	}
	// A replayed $events request can precede the follow baseline. The
	// result of an older call can't retire a newer owner of the same ID.
	apply(delivery{item: object{"type": "snapshot", "cursor": float64(3), "records": []any{
		object{"event": call(1, "old")}, object{"event": call(2, "new")}, object{"event": result(3, 1)},
	}}})
	if len(approvals) != 2 || approvals[1].EventID != "one" || approvals[1].Approval == nil || approvals[1].Approval.Path != "new" || approvals[1].Approval.Description != "create file" {
		t.Fatal("did not correlate snapshot")
	}
	raw, _ := json.Marshal(approvals[1])
	if strings.Contains(string(raw), "unrelated body") {
		t.Fatal("forwarded file contents")
	}
	emit := func(e object) { apply(delivery{item: object{"type": "event", "event": e}}) }
	emit(call(4, "ambiguous"))
	if len(approvals) != 3 || approvals[2].Approval != nil {
		t.Fatal("ambiguous call showed stale detail")
	}
	emit(result(5, 2))
	if len(approvals) != 3 {
		t.Fatal("reassigned existing approval to another operation")
	}
	apply(delivery{host: &Event{Type: "resolved", EventID: "one"}})
	request.EventID = "two"
	apply(delivery{host: &request})
	if last := approvals[len(approvals)-1]; last.Approval == nil || last.Approval.Path != "ambiguous" {
		t.Fatal("new approval missing current owner")
	}
}

func TestApprovalDelayedCall(t *testing.T) {
	trace := approvalTrace{}
	request := Event{Type: "approval", EventID: "one", CallID: "c", ToolName: "bash"}
	var got []Event
	emit := func(e Event) { got = append(got, e) }
	trace.host(request, emit)
	trace.observe(object{"type": "tool/call", "data": object{"callId": "c", "name": "different", "arguments": `{"command":"other"}`}}, 1)
	trace.refresh(emit)
	if len(got) != 1 || got[0].Approval != nil {
		t.Fatal("attached detail to a different tool")
	}
	trace.host(Event{Type: "resolved", EventID: "one"}, emit)
	trace.observe(object{"type": "turn/end"}, 2)
	trace.observe(object{"type": "tool/call", "data": object{"callId": "c", "name": "bash", "arguments": `{"command":"fixture"}`}}, 3)
	trace.refresh(emit)
	if len(got) != 2 {
		t.Fatal("late command resurrected retired request")
	}
}

func TestApprovalLateAcknowledgement(t *testing.T) {
	m := &mux{pending: map[string]pendingRequest{}}
	request := object{"type": "waterfall", "agentId": "s", "eventId": "reused", "event": "approval/request", "request": object{"toolName": "write"}}
	m.hostEvent(t.Context(), request)
	prior := m.pending["reused"].EventID
	m.hostEvent(t.Context(), request)
	if prior == "" || m.pending["reused"].EventID != prior {
		t.Fatal("duplicate created a new card")
	}
	m.hostEvent(t.Context(), object{"type": "cancel", "eventId": "reused"})
	m.hostEvent(t.Context(), request)
	current := m.pending["reused"].EventID
	m.publish(t.Context(), "reused", Event{Type: "resolved", EventID: prior})
	if current == "" || prior == current || m.pending["reused"].EventID != current {
		t.Fatal("late reply accepted for another occurrence")
	}
}
