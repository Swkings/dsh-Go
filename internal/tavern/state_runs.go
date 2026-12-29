package tavern

func (r stateResult) runResult(receipts []any) storyObject {
	result := storyObject{"committed": r.Applied, "issues": r.Issues, "receipts": receipts}
	if r.Applied {
		result["changes"], result["effects"] = r.Changes, r.Effects
	}
	return result
}

type stateToolRuns struct {
	calls       []storyObject
	batchIssues []any
	ruleIssues  []any
	issueStart  int
}

func (p *stateTurn) applyTools(normal bool) stateToolRuns {
	var runs stateToolRuns
	if p.roll != nil {
		runs = p.roll.staged
	}
	s := p.session
	for i, batch := range p.calls.batches() {
		runs.stage(s, batch, normal)
		// Resource limits reject every captured call but describe just one
		// problem with the response as a whole.
		if i == 0 && len(batch.issues) != 0 {
			switch batch.issues[0].(storyObject)["code"] {
			case "tool_call_limit", "tool_arguments_limit":
				runs.batchIssues = append(runs.batchIssues, batch.issues...)
			}
		}
		if batch.source == "" {
			runs.batchIssues = append(runs.batchIssues, storyObject{"code": p.calls.unassigned})
		}
	}
	return runs
}

func (runs *stateToolRuns) stage(s *stateSession, batch stateBatch, normal bool) {
	if normal && len(batch.issues) != 0 {
		// Preserve the original panel diagnostics in order, but count wire
		// errors only under the tool or batch that caused them.
		runs.ruleIssues = append(runs.ruleIssues, s.Issues[runs.issueStart:]...)
		s.Issues = append(s.Issues, batch.issues...)
		runs.issueStart = len(s.Issues)
	}
	if batch.source == "" {
		return
	}
	start := len(s.Receipts)
	accepted := normal && len(batch.issues) == 0 && s.apply(batch.ops, "model", batch.source)
	runs.calls = append(runs.calls, storyObject{
		"committed": accepted, "receipts": s.Receipts[start:], "issues": batch.issues,
	})
}

func (runs stateToolRuns) record(t tree, child int, result stateResult, ruleStart int, normal bool) {
	for _, tool := range runs.calls {
		if !result.Applied {
			tool["committed"] = false
		}
		t.recordRun("state.tool", child, tool)
	}
	if len(runs.batchIssues) != 0 {
		t.recordRun("state.tool_batch", child, storyObject{"committed": false, "issues": runs.batchIssues})
	}
	if normal {
		if runs.issueStart != 0 {
			result.Issues = append(runs.ruleIssues, result.Issues[runs.issueStart:]...)
		}
		t.recordRun("state.rules", child, result.runResult(result.Receipts[ruleStart:]))
	}
}
