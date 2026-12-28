package tavern

import "fmt"

type packEventTurn struct {
	config      *packEventConfig
	composition packEventComposition
	proposals   []eventProposal
	issue       storyObject
}

func (run *modelTurn) preparePackEvents() *packEventTurn {
	plan := run.replyPlan()
	if plan == nil || len(plan.Output.Events) == 0 {
		return nil
	}
	cfg := run.packs.events
	c := cfg.admitted(run.t, run.parent)
	if len(c.handlers) == 0 {
		return nil
	}
	proposals, issue := plan.authorizeEvents(cfg.registry(c))
	return &packEventTurn{cfg, c, proposals, issue}
}

func (ev *packEventTurn) publish(t tree, child int, saved fields, invocation string) error {
	raw := saved[packRuntimeKey]
	world := t[child].World
	if world != nil && world.packRuntime != nil {
		raw = world.packRuntime
	}
	var result eventResult
	if ev.issue != nil {
		result.issues = []any{ev.issue}
	} else {
		result = ev.composition.settle(raw, ev.proposals, invocation)
	}
	changed := result.valid && len(result.effects) > 0
	t.recordRun("director.event_apply", child, storyObject{"committed": changed, "effects": result.effects, "issues": result.issues})
	if !changed {
		return nil
	}

	for i, raw := range result.effects {
		effect := raw.(storyObject)
		effect["invocationId"], effect["effectId"] = invocation, fmt.Sprintf("%s:effect:%d", invocation, i)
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
	return t[child].publishEventEffects(invocation, result.effects, nil, result.issues)
}
