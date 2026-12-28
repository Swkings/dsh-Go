package tavern

import (
	"fmt"
	"slices"
)

// A turn freezes the admitted proposal batch and the branch's prompt ledger
// before the main request. The helper can finish a different plan mid-stream.
type eventTurn struct {
	definition eventDefinition
	ledger     storyObject
	proposals  []eventProposal
	condition  any
	issues     []any
	pending    map[string]*literalPrompt
	result     eventResult
}

func (p *stateTurn) prepareEvents(card fields, plan *directorPlan) {
	d := cardEvents(card)
	raw, exists := p.saved[eventKey]
	if !d.defined && !exists || d.defined && !d.executable {
		return
	}
	ledger := storyJSON(raw)
	if exists && eventRuntimeIssue(ledger) != nil {
		return
	}
	ev := p.cardPromptTurn(d, ledger)
	p.events = ev
	proposals, issue := d.authorize(plan)
	if issue != nil {
		ev.issues = append(ev.issues, issue)
		return
	}
	if len(proposals) == 0 {
		return
	}
	if p.session == nil {
		ev.condition, ev.issues = conditionDocument(card, p.saved)
		if len(ev.issues) > 0 {
			return
		}
	}
	ev.proposals = proposals
}

// A portable pack row moved into the card ledger has no local proof.
func cardPendingPrompts(ledger storyObject) []storyObject {
	return slices.DeleteFunc(packRows(ledger["pendingPrompts"]), func(prompt storyObject) bool {
		raw, marked := prompt["executionSource"]
		source, _ := raw.(storyObject)
		return marked && source["kind"] != "legacy"
	})
}

func (p *stateTurn) cardPromptTurn(d eventDefinition, ledger any) *eventTurn {
	ev := &eventTurn{definition: d, pending: map[string]*literalPrompt{}}
	ev.ledger, _ = ledger.(storyObject)
	for _, row := range cardPendingPrompts(ev.ledger) {
		if mark := p.offerEventPrompt(row["text"].(string)); mark != nil {
			ev.pending[row["id"].(string)] = mark
		}
	}
	return ev
}

func (p *stateTurn) offerEventPrompt(text string) *literalPrompt {
	text = trimWorldSpace(text)
	if text == "" {
		return nil
	}
	mark := &literalPrompt{optional: true}
	p.slots = append(p.slots, promptSlot{Role: "system", Content: text, Depth: 1, Order: 202, literal: mark})
	return mark
}

func (ev *eventTurn) apply(session *stateSession, invocation string) {
	if ev == nil || len(ev.proposals) == 0 {
		return
	}
	var runtime any
	if ev.ledger != nil {
		runtime = ev.ledger
	}
	ev.result = settleEvents(ev.definition, runtime, ev.ledger != nil, ev.proposals, invocation, session, ev.condition, session != nil)
	ev.issues = append(ev.issues, ev.result.issues...)
}

// Confirm only prompts retained by the final assembly. A reply may deliver
// an old prompt even if the new state candidate cannot be committed.
func (ev *eventTurn) publish(t tree, child int, invocation string, accepted bool) error {
	runtime := ev.ledger
	var effects []any
	if !accepted {
		ev.issues = append(ev.issues, storyIssue("director_event_state_not_committed", "", "The state changes were not committed."))
	} else if ev.result.valid {
		effects = ev.result.effects
		if ev.result.exists {
			runtime = ev.result.runtime.(storyObject)
		}
	}
	consumed := ev.finishPrompts(runtime, effects, invocation)
	changed := len(consumed) > 0 || len(effects) > 0 || !stateEqual(ev.ledger, runtime)
	if len(ev.proposals) > 0 || changed || len(ev.issues) > 0 {
		t.recordRun("director.event_apply", child, storyObject{"committed": changed, "effects": effects, "issues": ev.issues})
	}
	// A continuation reuses the same node. Diagnostics without a new
	// commit belong to the run summary, not the last committed effects.
	if !changed {
		return nil
	}
	if err := t[child].putMacroState(fields{eventKey: encoded(runtime)}); err != nil {
		return err
	}
	return t[child].publishEventEffects(invocation, effects, consumed, nil, ev.issues)
}

func (ev *eventTurn) finishPrompts(runtime storyObject, effects []any, invocation string) []string {
	var consumed []string
	pending, _ := runtime["pendingPrompts"].([]any)
	pending = slices.DeleteFunc(pending, func(item any) bool {
		id := item.(storyObject)["id"].(string)
		if mark := ev.pending[id]; mark != nil && mark.sent {
			consumed = append(consumed, id)
			return true
		}
		return false
	})
	for i, raw := range effects {
		effect := raw.(storyObject)
		if effect["executionSource"] != nil {
			continue
		}
		if prompt := stampEventEffect(effect, invocation, i); prompt != nil {
			pending = append(pending, prompt)
			runtime["pendingPrompts"] = pending
		}
	}
	if len(consumed) > 0 {
		runtime["pendingPrompts"] = pending
	}
	return consumed
}

func stampEventEffect(effect storyObject, invocation string, index int) storyObject {
	if _, set := effect["effectId"]; !set {
		effect["invocationId"], effect["effectId"] = invocation, fmt.Sprintf("%s:effect:%d", invocation, index)
	}
	if effect["type"] != "prompt" {
		return nil
	}
	prompt := storyObject{"id": effect["effectId"]}
	for _, key := range []string{"text", "invocationId", "source", "eventId", "runId", "handlerId", "actionIndex"} {
		prompt[key] = effect[key]
	}
	return prompt
}

func (n *node) publishEventEffects(invocation string, effects []any, consumed []string, packConsumed, diagnostics []any) error {
	// Expectations and proposal data can contain hidden values. Keep the
	// public effects and stable codes without exporting those receipts.
	extra, own := fields{}, fields{}
	if !readObject(n.Row["extra"], &extra) || !readObject(extra["dshgo"], &own) {
		return errShelfStorage
	}
	own["directorEventInvocation"] = encoded(storyObject{"version": 1, "id": invocation})
	own["directorEventEffects"] = encoded(stateRows(effects))
	own["directorEventPendingConsumed"] = encoded(append([]string{}, consumed...))
	if packConsumed != nil {
		own["directorEventPackPendingConsumed"] = encoded(packConsumed)
	} else {
		// A continuation can replace a mixed audit after a binding is removed.
		delete(own, "directorEventPackPendingConsumed")
	}
	issues := []storyObject{}
	for _, issue := range stateRows(diagnostics) {
		issues = append(issues, storyObject{"code": issue["code"]})
	}
	own["directorEventIssues"] = encoded(issues)
	extra["dshgo"] = encoded(own)
	n.Row["extra"] = encoded(extra)
	n.LegacyPackEventAudit = false
	return nil
}
