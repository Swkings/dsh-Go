package tavern

import (
	"fmt"
	"slices"
)

func (s *eventSettlement) judgeHandler(p eventProposal, h eventHandler) storyObject {
	row := storyObject{"handlerId": h.id, "consumed": false, "consumedOnce": false, "actionAccepted": false,
		"actions": []any{}, "issues": []any{}}
	switch {
	case s.consumed[[2]string{p.id, h.id}]:
		row["outcome"] = "already-consumed"
		return row
	case h.once && s.fired[h.id]:
		row["outcome"] = "once-skipped"
		return row
	case (s.session == nil || !s.allowState) && slices.ContainsFunc(h.actions, func(raw any) bool {
		return raw.(storyObject)["type"] == "state"
	}):
		// Mixed handlers require permission before even their first notice.
		row["outcome"] = "state-not-authorized"
		return row
	}
	data, exists := s.condition, true
	if s.session != nil {
		data, exists = s.session.Value, s.session.ValueExists
	}
	value, issues := evaluateStoryExpression(h.when, data)
	if len(issues) != 0 {
		issue := issues[0]
		if issue["code"] != "logic_coercion" {
			issue["path"] = fmt.Sprintf("/rules/%d/when", h.index)
		}
		row["outcome"], row["issues"] = "condition-error", []any{issue}
		s.issues = append(s.issues, issue)
		return row
	}
	row["matched"] = storyTruthy(value)
	if row["matched"] != true {
		row["outcome"] = "not-matched"
		return row
	}
	guards := make([]any, len(h.expect))
	ok := true
	for i, e := range h.expect {
		actual, present := stateLookup(data, e.path)
		present = present && exists
		match := present == e.exists && (!present || stateEqual(e.value, actual))
		guard := storyObject{"path": statePointer(e.path), "expectedExists": e.exists, "actualExists": present, "matched": match}
		if e.exists {
			guard["expectedValue"] = storyCopy(e.value)
		}
		if present {
			guard["actualValue"] = storyCopy(actual)
		}
		guards[i], ok = guard, ok && match
	}
	row["expect"] = guards
	if !ok {
		row["outcome"] = "precondition-failed"
		return row
	}
	var accepted, rejected bool
	actions, problems := []any{}, []any{}
	for i := range h.actions {
		action, took, failed := s.action(p, h, i)
		actions = append(actions, action)
		problems = append(problems, action["issues"].([]any)...)
		accepted, rejected = accepted || took, rejected || failed
		if s.limited {
			break
		}
	}
	s.issues = append(s.issues, problems...)
	row["actions"], row["issues"], row["actionAccepted"] = actions, problems, accepted
	if !accepted {
		row["outcome"] = "all-rejected"
		return row
	}
	s.consume(p, h)
	row["outcome"], row["consumed"], row["consumedOnce"] = "accepted", true, h.once
	if rejected {
		row["outcome"] = "partial"
	}
	return row
}

// Actions may both accept and reject operations. An accepted no-op still
// consumes the pair. An empty operation list does neither.
func (s *eventSettlement) action(p eventProposal, h eventHandler, i int) (storyObject, bool, bool) {
	path := fmt.Sprintf("/rules/%d/do/%d", h.index, i)
	if s.limited || s.actionCount >= 256 {
		s.limited = true
		issue := storyIssue("card_event_actions_limit", path, "Remaining actions stay pending; the shared invocation action budget is exhausted.")
		return storyObject{"index": i, "accepted": false, "skippedCount": len(h.actions) - i, "issues": []any{issue}}, false, true
	}
	s.actionCount++
	action := h.actions[i].(storyObject)
	if action["type"] == "state" {
		session := s.session
		start, prev := len(session.Receipts), len(session.Issues)
		ops := action["ops"].([]any)
		session.apply(ops, "rules", "directorEvent:"+h.id)
		receipts := session.Receipts[start:]
		accepted := 0
		for _, receipt := range receipts {
			if receipt.(storyObject)["accepted"] == true {
				accepted++
			}
		}
		// The operation limit folds the entire skipped suffix into one receipt.
		rejected := len(ops) - accepted
		return storyObject{"index": i, "type": "state", "acceptedCount": accepted, "rejectedCount": rejected,
			"receipts": storyCopy(receipts), "issues": storyCopy(session.Issues[prev:])}, accepted > 0, rejected > 0
	}
	effect := storyCopy(action).(storyObject)
	effect["source"], effect["eventId"], effect["runId"] = "directorEvent", p.id, p.runID
	effect["handlerId"], effect["actionIndex"] = h.id, i
	text, _ := directJSON(effect)
	if s.effectBytes+len(text) > 256*1024 {
		s.limited = true
		issue := storyIssue("card_event_effects_limit", path, "Remaining actions stay pending; the shared effect budget is 256 KiB of UTF-8 JSON.")
		return storyObject{"index": i, "accepted": false, "issues": []any{issue}}, false, true
	}
	s.effectBytes += len(text)
	row := storyObject{"index": i, "accepted": true, "effectIndex": len(s.effects), "effect": storyCopy(effect), "issues": []any{}}
	s.effects = append(s.effects, effect)
	if s.session != nil {
		row["stateEffectIndex"] = len(s.session.Effects)
		s.session.Effects = append(s.session.Effects, effect)
	}
	return row, true, false
}
