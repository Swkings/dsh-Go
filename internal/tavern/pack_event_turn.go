package tavern

type packEventTurn struct {
	card        *eventTurn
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
	if len(ev.pending) == 0 && len(ev.proposals) == 0 && ev.issue == nil && (ev.card == nil || len(ev.card.pending) == 0) {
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
	// The staged once rules already include this turn's world timers.
	if session != nil && session.PackRuntime != nil {
		raw = session.PackRuntime
	}
	if ev.issue != nil {
		ev.result.runtime = storyJSON(raw)
		ev.result.issues = []any{ev.issue}
	} else {
		ev.result = ev.composition.settleWithState(raw, ev.proposals, invocation, session, saved[eventKey])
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
	delta := fields{}
	var cardConsumed []string
	if ev.card != nil {
		ledger := ev.card.ledger
		if result.valid {
			ledger = result.hostRuntime
		}
		cardConsumed = ev.card.finishPrompts(ledger, result.effects, invocation)
		if len(cardConsumed) > 0 || !stateEqual(ledger, ev.card.ledger) {
			delta[eventKey] = encoded(ledger)
		}
	}
	if len(consumed) > 0 || result.valid && result.changed {
		delta[packRuntimeKey] = encoded(result.runtime)
		if ev.composition.native == nil {
			ev.config.snapshot.adopt(t, delta)
		}
	}
	changed := len(delta) > 0
	t.recordRun("director.event_apply", child, storyObject{"committed": changed, "effects": result.effects, "issues": result.issues})
	if !changed {
		return nil
	}

	if err := t[child].putMacroState(delta); err != nil {
		return err
	}
	// The merged ledger already owns the world timer delta. A subsequent
	// world-only publish would drop this invocation's event consumption.
	if world != nil && delta[packRuntimeKey] != nil {
		world.packRuntime = nil
	}
	return t[child].publishEventEffects(invocation, result.effects, cardConsumed, consumed, result.issues)
}
