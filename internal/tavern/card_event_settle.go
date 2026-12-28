package tavern

import "fmt"

type eventProposal struct {
	id, runID, name, data string
}

type eventResult struct {
	hostRuntime               storyObject
	changed                   bool
	valid, exists             bool
	runtime                   any
	receipts, effects, issues []any
}

type eventSettlement struct {
	eventResult
	session                  *stateSession
	condition                any
	allowState               bool
	consumed                 map[[2]string]bool
	fired                    map[string]bool
	actionCount, effectBytes int
	limited                  bool
}

// The caller authenticates the complete registry and director run. Proposal
// data remains inert, including when it happens to contain JSON operations.
func settleEvents(d eventDefinition, runtime any, exists bool, proposals []eventProposal, invocation string,
	session *stateSession, conditionState any, allowState bool) eventResult {
	s := eventSettlement{
		eventResult: eventResult{exists: exists, runtime: storyCopy(runtime), receipts: []any{}, effects: []any{},
			issues: storyCopy(d.issues).([]any)},
		session: session, condition: conditionState, allowState: allowState,
		consumed: map[[2]string]bool{}, fired: map[string]bool{},
	}
	var invalid []any
	if exists {
		if issue := eventRuntimeIssue(runtime); issue != nil {
			invalid = append(invalid, issue)
		}
	}
	if d.defined && !d.executable {
		invalid = append(invalid, storyIssue("card_event_definition", "", "The current event registry is not executable."))
	}
	if invocation == "" {
		invalid = append(invalid, storyIssue("card_event_capability", "", "Invocation id, definition fingerprint or authorized handler set is invalid."))
	}
	if session == nil && !storyFinite(conditionState) {
		invalid = append(invalid, storyIssue("card_event_condition_state", "", "The state carrier is unavailable; no event handler is executed."))
	}
	invalid = append(invalid, eventProposalIssues(proposals)...)
	s.issues = append(s.issues, invalid...)
	if len(proposals) > 32 {
		s.receipts = append(s.receipts, storyObject{"outcome": "rejected", "consumed": false, "proposalCount": len(proposals), "issues": invalid})
		return s.eventResult
	}
	s.valid = len(invalid) == 0
	if s.valid && exists {
		ledger := s.runtime.(storyObject)
		rows, _ := ledger["consumed"].([]any)
		for _, raw := range rows {
			row := raw.(storyObject)
			s.consumed[[2]string{row["eventId"].(string), row["handlerId"].(string)}] = true
		}
		ids, _ := ledger["firedHandlers"].([]any)
		for _, id := range ids {
			s.fired[id.(string)] = true
		}
	}
	if session != nil {
		s.actionCount, s.effectBytes, s.limited = session.actionCount, session.effectBytes, session.ruleLimit
	}
	byName := map[string][]eventHandler{}
	for _, h := range d.handlers {
		byName[h.name] = append(byName[h.name], h)
	}
	remaining := 256
	for _, p := range proposals {
		receipt := storyObject{
			"eventId": p.id, "runId": p.runID, "name": p.name, "data": p.data,
			"invocationId": invocation, "capabilityFingerprint": d.fingerprint,
			"outcome": "rejected", "consumed": false, "handlers": []any{}, "issues": storyCopy(invalid),
		}
		if s.valid {
			handlers := byName[p.name]
			s.judgeProposal(receipt, p, handlers, remaining)
			remaining -= min(remaining, len(handlers))
		}
		s.receipts = append(s.receipts, receipt)
	}
	if session != nil {
		session.actionCount, session.effectBytes, session.ruleLimit = s.actionCount, s.effectBytes, s.limited
	}
	return s.eventResult
}

func eventProposalIssues(proposals []eventProposal) []any {
	if len(proposals) > 32 {
		return []any{storyIssue("card_event_proposals_limit", "/proposals", "The whole proposal batch is rejected: at most 32 events are supported.")}
	}
	var issues []any
	ids, runs := map[string]bool{}, map[string]bool{}
	wire := make([]DirectorEvent, len(proposals))
	for i, p := range proposals {
		if p.id == "" || p.runID == "" || ids[p.id] || p.name == "" || len(p.name) > 1024 || len(p.data) > 16*1024 {
			issues = append(issues, storyIssue("card_event_proposal", fmt.Sprintf("/proposals/%d", i),
				"Event ids must be unique and nonempty, run ids nonempty, names 1–1024 UTF-8 bytes and data at most 16 KiB."))
		}
		if p.runID != "" {
			ids[p.id] = true
		}
		runs[p.runID] = true
		wire[i] = DirectorEvent{Name: p.name, Data: p.data}
	}
	if len(runs) > 1 {
		issues = append(issues, storyIssue("card_event_proposal_runs", "/proposals", "The admitted batch must come from one original director run."))
	}
	text, _ := directJSON(wire)
	if len(text) > 256*1024 {
		issues = append(issues, storyIssue("card_event_proposals_size", "/proposals", "The whole proposal batch exceeds 256 KiB of UTF-8 JSON."))
	}
	return issues
}

func (s *eventSettlement) judgeProposal(receipt storyObject, p eventProposal, handlers []eventHandler, remaining int) {
	rows := []any{}
	consumed, pending := false, false
	for i, h := range handlers {
		if i == remaining {
			issue := storyIssue("card_event_handlers_limit", "/proposals", "Remaining handler judgments stay pending; invocation limit is 256.")
			s.issues = append(s.issues, issue)
			rows = append(rows, storyObject{"handlerId": h.id, "outcome": "handler-limit", "consumed": false,
				"consumedOnce": false, "skippedCount": len(handlers) - i, "actions": []any{}, "issues": []any{issue}})
			pending = true
			break
		}
		row := s.judgeHandler(p, h)
		rows = append(rows, row)
		consumed = consumed || row["consumed"] == true
		switch row["outcome"] {
		case "accepted", "already-consumed", "once-skipped":
		default:
			pending = true
		}
	}
	receipt["handlers"], receipt["consumed"] = rows, consumed
	switch {
	case consumed && pending:
		receipt["outcome"] = "partial"
	case consumed:
		receipt["outcome"] = "accepted"
	case len(rows) == 0:
		receipt["outcome"] = "no-handler"
	case pending:
		receipt["outcome"] = "pending"
	default:
		receipt["outcome"] = "already-consumed"
	}
}

func (s *eventSettlement) consume(p eventProposal, h eventHandler) {
	if !s.exists {
		s.exists, s.runtime = true, storyObject{"version": 1}
	}
	ledger := s.runtime.(storyObject)
	rows, _ := ledger["consumed"].([]any)
	ledger["consumed"] = append(rows, storyObject{"eventId": p.id, "handlerId": h.id})
	s.consumed[[2]string{p.id, h.id}] = true
	if h.once {
		ids, _ := ledger["firedHandlers"].([]any)
		ledger["firedHandlers"] = append(ids, h.id)
		s.fired[h.id] = true
	}
}
