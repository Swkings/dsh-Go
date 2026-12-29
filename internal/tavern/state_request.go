package tavern

func (p *stateTurn) offerTool(strict bool) {
	s := p.session
	s.plan = stateModelPlan(s.root, s.baseline, s.baselineExists)
	s.Issues = append(s.Issues, s.plan.issues...)
	if s.plan.tool != nil && !strict {
		delete(s.plan.tool["function"].(storyObject), "strict")
	}
}

func (p *stateTurn) tools(deepSeek bool) []any {
	var tools []any
	if p.hasSession() && p.session.plan.tool != nil {
		tools = append(tools, p.session.plan.tool)
	}
	if p != nil && p.roll != nil && deepSeek {
		tools = append(tools, rollTool())
	}
	if p != nil && p.remember && deepSeek {
		tools = append(tools, rememberTool())
	}
	return tools
}

// Only the final model request can authorize writes. DeepSeek's assistant
// prefix and function calling cannot be active on the same request.
func (p *stateTurn) authorize(request map[string]any, deepSeek bool, messages []Message) *stateToolCalls {
	tools := p.tools(deepSeek)
	if len(tools) == 0 {
		return nil
	}
	if deepSeek {
		if len(messages) > 0 && messages[len(messages)-1].Role == "assistant" {
			return nil
		}
		request["thinking"] = storyObject{"type": "disabled"}
	}
	request["tools"] = tools
	p.calls = &stateToolCalls{remember: p.remember && deepSeek, memoryOnly: !p.hasSession() || p.session.plan.tool == nil}
	if p.roll != nil && deepSeek {
		p.calls.snapshot = &rollSnapshot{}
	}
	return p.calls
}

func (calls *stateToolCalls) hasOperations() bool {
	if calls != nil && calls.snapshot != nil && (calls.finish == "tool_calls" || calls.finish == "stop") {
		// The assistant may have finished writing before the last tool result.
		if calls.snapshot.seen || calls.snapshot.priorText && calls.blocked == "" {
			return true
		}
	}
	batches, proposals := calls.split()
	if len(proposals) > 0 {
		return true
	}
	for _, batch := range batches {
		if len(batch.ops) > 0 {
			return true
		}
	}
	return false
}

func (run *modelTurn) prepareTools(turn *macroContext, actor, address string) error {
	p, err := run.prepareState(turn.generation)
	if err != nil {
		return err
	}
	turn.stateTurn = p
	if turn.generation == "impersonate" || turn.generation == "continue" && turn.preset.actions().Prefill {
		return nil
	}
	ordinary := run.t.rememberEnabled() || run.t[0].RollEnabled
	if !p.hasSession() && !ordinary {
		return nil
	}
	target, err := endpoint(address)
	if err != nil {
		return err
	}
	deepSeek := deepSeekEndpoint(target)
	if p.hasSession() {
		p.offerTool(deepSeek)
	}
	if !deepSeek || !ordinary {
		return nil
	}
	policy, err := run.ordinaryPolicy(actor)
	if err != nil || !policy.remember && !policy.roll {
		return err
	}
	if p == nil {
		turn.stateTurn = &stateTurn{}
	}
	turn.stateTurn.remember = policy.remember
	if policy.roll {
		turn.stateTurn.roll = &rollTurn{run: run}
	}
	return nil
}
