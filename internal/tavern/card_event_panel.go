package tavern

import (
	"encoding/json"
	"regexp"
	"slices"
)

var eventCode = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func (t tree) eventPanel(host hostGameplay) storyObject {
	card := host.card
	leaf := t.leaf()
	saved := t.storyState(leaf)
	d := cardEvents(card)
	raw, exists := saved[eventKey]
	if !d.defined && !exists {
		return t.packEventPanel(host, leaf, saved)
	}
	if saved[packConfigKey] != nil && !t.eventHostState(leaf, card, saved) {
		return storyObject{"valid": false, "executable": false, "issues": []string{"gameplay_state_unavailable"}}
	}
	if card == nil || host.story != nil && host.story.protected || t.protectedBranch(leaf) {
		return storyObject{"valid": false, "executable": false, "issues": []string{"director_protected"}}
	}
	ledger, _ := storyJSON(raw).(storyObject)
	valid := !d.defined || d.executable
	issues := d.issues
	if exists {
		if issue := eventRuntimeIssue(ledger); issue != nil {
			valid = false
			ledger = nil
			issues = append(issues, issue)
		}
	}
	count := func(key string) int { rows, _ := ledger[key].([]any); return len(rows) }
	result := storyObject{
		"valid": valid, "executable": d.executable, "handlers": len(d.handlers),
		"consumed": count("consumed"), "fired": count("firedHandlers"), "pending": len(cardPendingPrompts(ledger)),
	}
	var codes []string
	if valid && d.executable && (saved[packConfigKey] != nil || host.events != nil && host.events.composition.legacy.defined) {
		if pack := t.packEventPanel(host, leaf, saved); pack["handlers"] != nil {
			result["pack"], result["card"] = true, true
			for _, key := range []string{"handlers", "consumed", "fired", "pending"} {
				result[key] = result[key].(int) + pack[key].(int)
			}
			codes, _ = pack["issues"].([]string)
		}
	}
	t[leaf].eventSummary(result, valid, issues, codes)
	return result
}

func (n *node) eventSummary(result storyObject, valid bool, issues []any, codes []string) {
	var extra struct {
		DSHGo struct{ DirectorEventEffects, DirectorEventIssues []any }
	}
	if !n.LegacyPackEventAudit {
		json.Unmarshal(n.Row["extra"], &extra)
	}
	notices, unlocks := []string{}, []string{}
	if valid {
		for _, effect := range stateRows(extra.DSHGo.DirectorEventEffects) {
			switch effect["type"] {
			case "notice":
				if text, ok := effect["text"].(string); ok {
					notices = append(notices, text)
				}
			case "unlock":
				title, _ := effect["title"].(string)
				if title == "" {
					title, _ = effect["id"].(string)
				}
				if title != "" {
					unlocks = append(unlocks, title)
				}
			}
		}
	}
	for _, issue := range stateRows(append(issues, extra.DSHGo.DirectorEventIssues...)) {
		if code, ok := issue["code"].(string); ok && eventCode.MatchString(code) && !slices.Contains(codes, code) {
			codes = append(codes, code)
		}
	}
	result["notices"], result["unlocks"], result["issues"] = notices, unlocks, append([]string{}, codes...)
}
