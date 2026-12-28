package tavern

import (
	"encoding/json"
	"slices"
)

// Only the caller can authenticate the plan and branch. Resolve exact wire
// targets before applying the native proposal byte limits to their local names.
func (c packEventComposition) settle(raw json.RawMessage, proposals []eventProposal, invocation string) eventResult {
	return c.settleWithState(raw, proposals, invocation, nil, nil)
}

func (c packEventComposition) settleWithState(raw json.RawMessage, proposals []eventProposal, invocation string, session *stateSession, host json.RawMessage) eventResult {
	value := storyJSON(raw)
	root, _ := value.(storyObject)
	bindings, _ := root["bindings"].(storyObject)
	if raw == nil {
		bindings = storyObject{}
	} else if !storyVersionOne(root["v"]) {
		bindings = nil
	}
	targets := map[string][]packEventHandler{}
	allowState := session != nil && c.hostState != nil && c.stateGrant != ""
	for _, h := range c.handlers {
		if c.hostState != nil && !allowState {
			continue
		}
		// A mixed handler cannot run its local actions without prompt consent.
		if slices.ContainsFunc(h.actions, func(raw any) bool {
			a, _ := raw.(storyObject)
			allowed := a["type"] == "notice" || a["type"] == "unlock" ||
				a["type"] == "prompt" && c.promptGrant != "" || a["type"] == "state" && allowState
			return !allowed || !stateActionValid(a)
		}) {
			continue
		}
		targets[h.wireName] = append(targets[h.wireName], h)
	}
	local := proposals
	if len(proposals) <= 32 {
		local = slices.Clone(proposals)
		for i, p := range proposals {
			if hs := targets[p.name]; len(hs) > 0 {
				local[i].name = hs[0].name
			}
		}
	}
	s := eventSettlement{eventResult: eventResult{
		exists: raw != nil, runtime: value, receipts: []any{}, effects: []any{}, issues: []any{},
	}}
	if allowState {
		s.session, s.allowState = session, true
		s.actionCount, s.effectBytes, s.limited = session.actionCount, session.effectBytes, session.ruleLimit
	}
	if invocation == "" {
		s.issues = append(s.issues, storyIssue("card_event_capability", "", "An invocation id is required."))
	}
	s.issues = append(s.issues, eventProposalIssues(local)...)
	if len(proposals) > 32 {
		s.receipts = append(s.receipts, storyObject{"outcome": "rejected", "consumed": false, "proposalCount": len(proposals), "issues": storyCopy(s.issues)})
		return s.eventResult
	}
	s.valid = len(s.issues) == 0
	remaining := 256
	// One ordered pass shares all action budgets and the staged state.
	// Only a literal card proposal can reach the original consumption domain.
	cardRules := map[string][]eventHandler{}
	for _, h := range c.legacy.handlers {
		cardRules[h.name] = append(cardRules[h.name], h)
	}
	s.hostRuntime, _ = storyJSON(host).(storyObject)
	cardDomain := readEventDomain(s.hostRuntime, "firedHandlers")
	domains := map[packExecutionSource]packEventDomain{}
	rules := map[string][]eventHandler{}
	for i, p := range local {
		receipt := storyObject{
			"eventId": p.id, "runId": p.runID, "name": p.name, "data": p.data, "invocationId": invocation,
			"outcome": "no-handler", "consumed": false, "handlers": []any{}, "issues": []any{},
		}
		s.receipts = append(s.receipts, receipt)
		wire := proposals[i].name
		handlers := targets[wire]
		if len(handlers) > 0 {
			receipt["executionSource"] = handlers[0].source.identity()
		}
		if !s.valid {
			receipt["outcome"], receipt["issues"] = "rejected", storyCopy(s.issues)
			continue
		}
		if len(handlers) == 0 {
			if legacy := cardRules[wire]; len(legacy) > 0 {
				s.exists, s.runtime = s.hostRuntime != nil, s.hostRuntime
				s.consumed, s.fired = cardDomain.consumed, cardDomain.fired
				s.judgeProposal(receipt, p, legacy, remaining)
				s.hostRuntime, _ = s.runtime.(storyObject)
				remaining -= min(remaining, len(legacy))
			}
			continue
		}
		source := handlers[0].source
		domain, ok := domains[source]
		if !ok {
			domain = readPackEventDomain(bindings, source)
			domains[source] = domain
		}
		if domain.issue != "" {
			s.failPackEvents(receipt, handlers, remaining, domain.issue)
		} else {
			// Each proposal writes only its accepted pairs into a fresh delta.
			// The action, judgment and byte budgets span all sources.
			s.exists, s.runtime = false, nil
			s.consumed, s.fired = domain.consumed, domain.fired
			if rules[wire] == nil {
				rules[wire] = packEventRules(handlers)
			}
			s.judgeProposal(receipt, p, rules[wire], remaining)
			if s.exists {
				s.changed = true
				source.appendEventDelta(bindings, s.runtime.(storyObject))
			}
		}
		for j, row := range receipt["handlers"].([]any) {
			handlers[j].mark(row.(storyObject))
		}
		remaining -= min(remaining, len(handlers))
	}
	if allowState {
		session.actionCount, session.effectBytes, session.ruleLimit = s.actionCount, s.effectBytes, s.limited
	}
	if raw == nil && s.changed {
		value = storyObject{"v": 1, "bindings": bindings}
	}
	s.runtime, s.exists = value, raw != nil || s.changed
	return s.eventResult
}

// The complete source metadata counts towards the effect byte budget.
func packEventRules(handlers []packEventHandler) []eventHandler {
	rules := make([]eventHandler, len(handlers))
	for j, h := range handlers {
		rules[j] = h.eventHandler
		rules[j].actions = storyCopy(h.actions).([]any)
		for _, raw := range rules[j].actions {
			h.mark(raw.(storyObject))
		}
	}
	return rules
}

func (h packEventHandler) mark(row storyObject) {
	row["executionSource"], row["localId"], row["sourceIndex"] = h.source.identity(), h.id, h.index
}

type packEventDomain struct {
	consumed map[[2]string]bool
	fired    map[string]bool
	issue    string
}

func readPackEventDomain(bindings storyObject, source packExecutionSource) packEventDomain {
	if bindings == nil {
		return packEventDomain{issue: "pack_runtime_shape"}
	}
	if issue := packEventLedgerIssue(bindings, source); issue != "" {
		return packEventDomain{issue: issue}
	}
	row, _ := bindings[source.bindingID].(storyObject)
	if epoch, ok := stateNativeInt(row["onceEpoch"]); !ok || epoch < int64(source.onceEpoch) {
		return readEventDomain(nil, "once")
	}
	events, _ := row["events"].(storyObject)
	return readEventDomain(events, "once")
}

func readEventDomain(events storyObject, onceKey string) packEventDomain {
	d := packEventDomain{consumed: map[[2]string]bool{}, fired: map[string]bool{}}
	for _, pair := range packRows(events["consumed"]) {
		d.consumed[[2]string{pair["eventId"].(string), pair["handlerId"].(string)}] = true
	}
	ids, _ := events[onceKey].([]any)
	for _, id := range ids {
		d.fired[id.(string)] = true
	}
	return d
}

func (source packExecutionSource) appendEventDelta(bindings, delta storyObject) {
	row := packChild(bindings, source.bindingID)
	if epoch, ok := stateNativeInt(row["onceEpoch"]); !ok || epoch < int64(source.onceEpoch) {
		// Epoch rollover removes old domains only after a successful action.
		delete(row, "rules")
		delete(row, "events")
		delete(row, "worldInfo")
		row["installedPackId"], row["onceEpoch"] = source.installedPackID, source.onceEpoch
	}
	events := packChild(row, "events")
	pairs, _ := events["consumed"].([]any)
	events["consumed"] = append(pairs, delta["consumed"].([]any)...)
	if added, ok := delta["firedHandlers"].([]any); ok {
		ids, _ := events["once"].([]any)
		events["once"] = append(ids, added...)
	}
}

// A damaged domain is not empty. Keep these handlers pending while allowing
// other admitted sources in the same invocation to settle.
func (s *eventSettlement) failPackEvents(receipt storyObject, handlers []packEventHandler, remaining int, code string) {
	rows := []any{}
	for i, h := range handlers {
		issue := storyIssue(code, "/dshgoPackRuntime", "The saved event domain is unavailable and was preserved.")
		issue["source"] = h.source.identity()
		row := storyObject{"handlerId": h.id, "outcome": "runtime-error", "consumed": false, "consumedOnce": false, "actionAccepted": false, "actions": []any{}}
		if i == remaining {
			issue = storyIssue("card_event_handlers_limit", "/proposals", "Remaining handler judgments stay pending; invocation limit is 256.")
			row["outcome"], row["skippedCount"] = "handler-limit", len(handlers)-i
		}
		s.issues = append(s.issues, issue)
		row["issues"] = []any{issue}
		rows = append(rows, row)
		if i == remaining {
			break
		}
	}
	receipt["outcome"], receipt["handlers"] = "pending", rows
}
