package tavern

func (p *stateTurn) offerTool(strict bool) {
	s := p.session
	s.plan = stateModelPlan(s.root, s.baseline, s.baselineExists)
	s.Issues = append(s.Issues, s.plan.issues...)
	if s.plan.tool != nil && !strict {
		delete(s.plan.tool["function"].(storyObject), "strict")
	}
}

// Only the final model request can authorize writes. DeepSeek's assistant
// prefix and function calling cannot be active on the same request.
func (p *stateTurn) authorize(request map[string]any, deepSeek bool, messages []Message) *stateToolCalls {
	if !p.hasSession() || p.session.plan.tool == nil {
		return nil
	}
	if deepSeek {
		if len(messages) > 0 && messages[len(messages)-1].Role == "assistant" {
			return nil
		}
		request["thinking"] = storyObject{"type": "disabled"}
	}
	request["tools"] = []any{p.session.plan.tool}
	p.calls = &stateToolCalls{}
	return p.calls
}

func (calls *stateToolCalls) hasOperations() bool {
	for _, batch := range calls.batches() {
		if len(batch.ops) > 0 {
			return true
		}
	}
	return false
}
