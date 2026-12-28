package tavern

type packEventTurn struct {
	config      *packEventConfig
	composition packEventComposition
	proposals   []eventProposal
	issue       storyObject
	pending     []packEventPrompt
	result      eventResult
}

func (run *modelTurn) preparePackEvents(p *stateTurn) *packEventTurn {
	cfg := run.packs.events
	c := cfg.admitted(run.t, run.parent)
	if len(c.handlers) == 0 || c.hostState != nil && p.session == nil {
		return nil
	}
	ev := &packEventTurn{config: cfg, composition: c}
	if plan := run.replyPlan(); plan != nil && len(plan.Output.Events) > 0 {
		ev.proposals, ev.issue = plan.authorizeEvents(cfg.registry(c))
	}
	ev.offerPrompts(run.t, run.parent, p)
	if len(ev.pending) == 0 && len(ev.proposals) == 0 && ev.issue == nil {
		return nil
	}
	return ev
}

func packEventRuntime(world *worldState, saved fields) []byte {
	raw := saved[packRuntimeKey]
	if world != nil && world.packRuntime != nil {
		raw = world.packRuntime
	}
	return raw
}

func (ev *packEventTurn) apply(world *worldState, saved fields, invocation string, session *stateSession) {
	raw := packEventRuntime(world, saved)
	if ev.issue != nil {
		ev.result.runtime = storyJSON(raw)
		ev.result.issues = []any{ev.issue}
	} else {
		ev.result = ev.composition.settleWithState(raw, ev.proposals, invocation, session)
	}
}

func (ev *packEventTurn) publish(t tree, child int, saved fields, invocation string, accepted bool) error {
	world := t[child].World
	result := ev.result
	if !accepted {
		// State validation rejects the entire new candidate, never delivery
		// of a previous prompt already present in the completed request.
		issue := storyIssue("director_event_state_not_committed", "", "The state changes were not committed.")
		result = eventResult{runtime: storyJSON(packEventRuntime(world, saved)), issues: append(result.issues, issue)}
	}
	consumed := ev.finishPrompts(&t[child], result, invocation)
	changed := len(consumed) > 0 || result.valid && result.changed
	t.recordRun("director.event_apply", child, storyObject{"committed": changed, "effects": result.effects, "issues": result.issues})
	if !changed {
		return nil
	}

	delta := fields{packRuntimeKey: encoded(result.runtime)}
	ev.config.snapshot.adopt(t, delta)
	if err := t[child].putMacroState(delta); err != nil {
		return err
	}
	// The merged ledger already owns the world timer delta. A subsequent
	// world-only publish would drop this invocation's event consumption.
	if world != nil {
		world.packRuntime = nil
	}
	return t[child].publishEventEffects(invocation, result.effects, nil, consumed, result.issues)
}
