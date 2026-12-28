package tavern

type packEventTurn struct {
	config      *packEventConfig
	composition packEventComposition
	proposals   []eventProposal
	issue       storyObject
	pending     []packEventPrompt
}

func (run *modelTurn) preparePackEvents(p *stateTurn) *packEventTurn {
	cfg := run.packs.events
	c := cfg.admitted(run.t, run.parent)
	if len(c.handlers) == 0 {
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

func (ev *packEventTurn) publish(t tree, child int, saved fields, invocation string) error {
	raw := saved[packRuntimeKey]
	world := t[child].World
	if world != nil && world.packRuntime != nil {
		raw = world.packRuntime
	}
	var result eventResult
	if ev.issue != nil {
		result.runtime = storyJSON(raw)
		result.issues = []any{ev.issue}
	} else {
		result = ev.composition.settle(raw, ev.proposals, invocation)
	}
	consumed := ev.finishPrompts(&t[child], result, invocation)
	changed := len(consumed) > 0 || result.valid && len(result.effects) > 0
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
