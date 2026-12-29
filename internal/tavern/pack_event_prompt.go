package tavern

import (
	"crypto/sha256"
	"fmt"
	"slices"
)

type packEventPrompt struct {
	source   packExecutionSource
	id, text string
	mark     *literalPrompt
}

// Pending records are portable. Authenticate the complete local row on the
// selected path, including its source and the grant under which it was issued.
// A later successful event cannot legitimize a queue supplied by an import.
func (c packEventComposition) promptProof(row storyObject) string {
	return fmt.Sprintf("%x", sha256.Sum256(encoded([]any{c.promptGrant, row})))
}

func (cfg *packEventConfig) pendingPrompts(c packEventComposition, t tree, leaf int, saved fields) []packEventPrompt {
	if c.promptGrant == "" {
		return nil
	}
	if id, _ := storyJSON(saved[packConfigKey]).(string); id != cfg.configID() {
		// The selected legacy branch keeps its original ID until a state
		// operation commits. It still needs this grant's private proof below.
		s := t[0].PackStates[id]
		if c.native == nil || s.LegacyCheck == "" || !t.verifiedLegacyQueue(leaf, s.LegacyCheck, saved[packRuntimeKey]) {
			return nil
		}
	}
	issued := map[string]bool{}
	for i := leaf; i != 0; i = t[i].Parent {
		for _, proof := range t[i].PackPromptProof {
			issued[proof] = true
		}
	}
	root, _ := storyJSON(saved[packRuntimeKey]).(storyObject)
	bindings, _ := root["bindings"].(storyObject)
	var pending []packEventPrompt
	var previous packExecutionSource
	for _, h := range c.handlers {
		if h.source == previous {
			continue
		}
		previous = h.source
		row, _ := bindings[h.source.bindingID].(storyObject)
		events, _ := row["events"].(storyObject)
		domain := readPackEventDomain(bindings, h.source)
		for _, prompt := range packRows(events["pendingPrompts"]) {
			if !issued[c.promptProof(prompt)] || !stateEqual(prompt["executionSource"], h.source.identity()) {
				continue
			}
			pair := [2]string{prompt["eventId"].(string), prompt["handlerId"].(string)}
			if domain.consumed[pair] {
				pending = append(pending, packEventPrompt{source: h.source, id: prompt["id"].(string), text: prompt["text"].(string)})
			}
		}
	}
	return pending
}

func (ev *packEventTurn) offerPrompts(t tree, leaf int, p *stateTurn) {
	if d := ev.composition.legacy; d.defined {
		ev.card = p.cardPromptTurn(d, storyJSON(p.saved[eventKey]))
	}
	ev.pending = ev.config.pendingPrompts(ev.composition, t, leaf, p.saved)
	for i := range ev.pending {
		ev.pending[i].mark = p.offerEventPrompt(ev.pending[i].text)
	}
}

// The caller commits only complete replies. A failed new proposal does not
// undo delivery of an older, independently authorized prompt.
func (ev *packEventTurn) finishPrompts(n *node, result eventResult, invocation string) []any {
	root, _ := result.runtime.(storyObject)
	bindings, _ := root["bindings"].(storyObject)
	consumed := []any{}
	sent := map[string]map[string]bool{}
	for _, p := range ev.pending {
		if p.mark == nil || !p.mark.sent {
			continue
		}
		if sent[p.source.bindingID] == nil {
			sent[p.source.bindingID] = map[string]bool{}
		}
		sent[p.source.bindingID][p.id] = true
		consumed = append(consumed, storyObject{"source": p.source.identity(), "id": p.id})
	}
	for id, ids := range sent {
		events := bindings[id].(storyObject)["events"].(storyObject)
		events["pendingPrompts"] = slices.DeleteFunc(events["pendingPrompts"].([]any), func(item any) bool {
			return ids[item.(storyObject)["id"].(string)]
		})
	}
	for i, raw := range result.effects {
		effect := raw.(storyObject)
		if effect["executionSource"] == nil {
			continue
		}
		prompt := stampEventEffect(effect, invocation, i)
		if prompt == nil {
			continue
		}
		prompt["executionSource"] = effect["executionSource"]
		id := effect["executionSource"].(storyObject)["bindingId"].(string)
		events := bindings[id].(storyObject)["events"].(storyObject)
		queue, _ := events["pendingPrompts"].([]any)
		events["pendingPrompts"] = append(queue, prompt)
		n.PackPromptProof = append(n.PackPromptProof, ev.composition.promptProof(prompt))
	}
	return consumed
}
