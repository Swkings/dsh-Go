package tavern

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
)

type stateRule struct {
	key     string
	index   int
	once    bool
	when    any
	actions []any
	pack    *packRuleOwner
}

func (s *stateSession) annotations(obj storyObject, path string, known ...string) {
	for _, key := range storyKeys(obj) {
		if slices.Contains(known, key) {
			continue
		}
		issue := storyIssue("rule_unknown", stateChild(path, key), "Unknown rule metadata is preserved.")
		if path == "" {
			issue["code"], issue["message"] = "state_unknown", "Unknown state field is preserved."
		}
		issue["kind"] = "unknown"
		s.Issues = append(s.Issues, issue)
	}
}

func (s *stateSession) compileRules(definition storyObject) []stateRule {
	s.annotations(definition, "", "schema", "init", "rules", "pin", "summary", "depth", "role")
	raw, ok := definition["rules"]
	if !ok {
		return nil
	}
	rows, ok := raw.([]any)
	if !ok {
		s.Issues = append(s.Issues, storyIssue("rules_shape", "/rules", "rules must be an array."))
		return nil
	}
	if len(rows) > 256 {
		s.Issues = append(s.Issues, storyIssue("rules_limit", "/rules", "Rules after index 255 are not executed."))
	}
	// A conflicting declaration disables all occurrences, even when the
	// duplicate itself is malformed or beyond the executable prefix.
	counts := map[string]int{}
	for _, raw := range rows {
		row, _ := raw.(storyObject)
		if id, ok := row["id"].(string); ok {
			counts[id]++
		}
	}
	occurrences := map[string]int{}
	var rules []stateRule
	for i, raw := range rows[:min(256, len(rows))] {
		row, _ := raw.(storyObject)
		path := fmt.Sprintf("/rules/%d", i)
		r, issue := compileStateRule(row, path, counts, occurrences)
		if issue != nil {
			s.Issues = append(s.Issues, issue)
			continue
		}
		r.index = i
		rules = append(rules, r)
		s.annotations(row, path, "id", "when", "once", "do")
	}
	return rules
}

func compileStateRule(raw storyObject, path string, counts, occurrences map[string]int) (stateRule, storyObject) {
	when, hasWhen := raw["when"]
	actions, hasActions := raw["do"].([]any)
	_, hasID := raw["id"]
	_, hasOnce := raw["once"]
	id, idOK := raw["id"].(string)
	once, onceOK := raw["once"].(bool)
	if !hasWhen || !hasActions || hasID && !idOK || hasOnce && !onceOK {
		return stateRule{}, storyIssue("rule_shape", path, "A rule requires when, an action array, and valid optional id/once fields.")
	}
	if hasID && counts[id] > 1 {
		return stateRule{}, storyIssue("rule_duplicate_id", path, "Every rule sharing this explicit id is disabled.")
	}
	key := "id:" + id
	if !hasID {
		var b strings.Builder
		writeStoryCanonical(&b, raw)
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte(b.String())))
		key = fmt.Sprintf("auto:%s:%d", hash, occurrences[hash])
		occurrences[hash]++
	}
	if issues := compileStoryExpression(when); len(issues) != 0 {
		issues[0]["path"] = path + "/when"
		return stateRule{}, issues[0]
	}
	for i, raw := range actions {
		action, ok := raw.(storyObject)
		p := fmt.Sprintf("%s/do/%d", path, i)
		if !ok || !storyFinite(action) {
			return stateRule{}, storyIssue("rule_action", p, "Action must be a finite JSON object.")
		}
		if !stateActionValid(action) {
			return stateRule{}, storyIssue("rule_action", p, "Unsupported or malformed action disables this rule.")
		}
	}
	return stateRule{key: key, when: when, once: once, actions: actions}, nil
}

func stateActionValid(action storyObject) bool {
	switch action["type"] {
	case "state":
		_, ok := action["ops"].([]any)
		return ok && len(action) == 2
	case "prompt", "notice":
		_, ok := action["text"].(string)
		return ok && len(action) == 2
	case "event":
		_, name := action["name"].(string)
		_, data := action["data"]
		return name && data && len(action) == 3
	case "unlock":
		_, id := action["id"].(string)
		_, title := action["title"].(string)
		return id && (action["kind"] == "ending" || action["kind"] == "achievement") &&
			(len(action) == 3 || len(action) == 4 && title)
	}
	return false
}

func (s *stateSession) ledger() storyObject {
	if !s.RuntimeExists {
		s.RuntimeExists = true
		s.Runtime = storyObject{"version": 1}
	}
	return s.Runtime.(storyObject)
}

func (s *stateSession) judge(rule stateRule, fired []any) storyObject {
	status := "once_skipped"
	var matched any
	var issues []any
	var skipped bool
	if rule.once {
		if rule.pack != nil {
			var issue storyObject
			skipped, issue = s.packFired(rule.pack)
			if issue != nil {
				status, issues = "runtime_error", []any{issue}
			}
		} else {
			skipped = slices.Contains(fired, any(rule.key))
		}
	}
	if !skipped && len(issues) == 0 {
		result, problems := evaluateStoryExpression(rule.when, s.Value)
		if len(problems) != 0 {
			status = "condition_error"
			problems[0]["path"] = fmt.Sprintf("/rules/%d/when", rule.index)
			issues = []any{problems[0]}
		} else {
			matched = storyTruthy(result)
			status = "not_matched"
			if matched == true {
				status = "matched"
			}
		}
	}
	op := storyObject{"op": "rule", "id": rule.key}
	receipt := s.receipt("rules", rule.key, op, len(issues) == 0, false, stateCandidate{Issues: issues})
	if rule.pack != nil {
		rule.pack.mark(receipt)
		receipt["sourceIndex"] = rule.index
	}
	receipt["status"], receipt["matched"], receipt["consumedOnce"] = status, matched, false
	return receipt
}

func (s *stateSession) runRules(rules []stateRule) {
	ledger, _ := s.Runtime.(storyObject)
	fired, _ := ledger["firedRules"].([]any)
	packChanged := false
	for _, rule := range rules {
		judgment := s.judge(rule, fired)
		if judgment["matched"] != true {
			continue
		}
		successful := false
		for j, raw := range rule.actions {
			path := fmt.Sprintf("/rules/%d/do/%d", rule.index, j)
			if s.actionCount >= 256 {
				s.Issues = append(s.Issues, storyIssue("rule_actions_limit", path, "Remaining rule actions are not executed; invocation limit is 256."))
				s.ruleLimit = true
				break
			}
			s.actionCount++
			action := raw.(storyObject)
			if action["type"] == "state" {
				first := len(s.Receipts)
				if s.apply(action["ops"].([]any), "rules", rule.key) {
					successful = true
				}
				if rule.pack != nil {
					for _, receipt := range s.Receipts[first:] {
						rule.pack.mark(receipt.(storyObject))
					}
				}
				continue
			}
			// Events are inert effects. No script, named handler, or macro is run.
			effect := storyCopy(action).(storyObject)
			effect["ruleId"], effect["source"] = rule.key, "rules"
			if rule.pack != nil {
				rule.pack.mark(effect)
				effect["sourceIndex"], effect["actionIndex"] = rule.index, j
			}
			text, _ := directJSON(effect)
			s.effectBytes += len(text)
			if s.effectBytes > 256*1024 {
				s.Issues = append(s.Issues, storyIssue("rule_effects_limit", path, "Remaining actions are not executed; effect UTF-8 limit is 256 KiB."))
				s.ruleLimit = true
				break
			}
			s.Effects = append(s.Effects, effect)
			if rule.pack == nil {
				s.ledger()
			}
			successful = true
		}
		if rule.once && successful {
			if rule.pack != nil {
				s.consumePackRule(rule.pack)
				packChanged = true
			} else {
				fired = append(fired, rule.key)
				s.ledger()["firedRules"] = fired
			}
			judgment["consumedOnce"] = true
		}
		judgment["actionAccepted"] = successful
		if s.ruleLimit {
			break
		}
	}
	if packChanged {
		s.PackRuntime = encoded(s.packRuntime)
	}
}
