package tavern

import "strconv"

// Dart concatenates the display rules but executes each source's own registry.
// Every slot must be eligible in both engines, before any local grant exists.
func (cfg *packStateConfig) matchesLegacyRegistries(refs map[string]storyObject, facts, effective storyObject) bool {
	if cfg.events == nil {
		return facts["present"] == false && stateEqual(facts["registries"], []any{})
	}
	if facts["present"] != true || facts["executable"] != nil || len(cfg.events.issues) != 0 {
		return false
	}
	registries, display := []any{}, []any{}
	remaining := cfg.events.handlers
	for _, binding := range cfg.snapshot.Bindings {
		if binding.EventRules == nil {
			continue
		}
		registry, _ := storyJSON(binding.EventRules).(storyObject)
		rules, _ := registry["rules"].([]any)
		handlers := []any{}
		for i := range rules {
			if len(remaining) == 0 || remaining[0].source.bindingID != binding.BindingID || remaining[0].index != i {
				return false
			}
			h := remaining[0]
			remaining = remaining[1:]
			handlers = append(handlers, storyObject{"index": i, "localId": h.id, "name": h.name, "sourcePath": "/director/eventRules/rules/" + strconv.Itoa(i)})
		}
		registries = append(registries, storyObject{"source": refs[binding.BindingID], "raw": registry, "executable": true, "issues": []any{}, "handlers": handlers})
		display = append(display, rules...)
	}
	effective["director"] = storyObject{"eventRules": storyObject{"v": 1, "rules": display}}
	return len(remaining) == 0 && stateEqual(facts["registries"], registries)
}

func (cfg *packStateConfig) validLegacyEvents(rows storyObject, source packExecutionSource) bool {
	if cfg.events == nil || packEventLedgerIssue(rows, source) != "" {
		return false
	}
	row := rows[source.bindingID].(storyObject)
	events := row["events"].(storyObject)
	for key := range events {
		if key != "consumed" && key != "once" && (key != "pendingPrompts" || !stateEqual(events[key], []any{})) {
			return false
		}
	}
	known := map[string]bool{}
	for _, handler := range cfg.events.handlers {
		if handler.source == source {
			known[handler.id] = handler.once
		}
	}
	// A once record needs one consumed pair for this same binding and
	// handler. An identically named state rule belongs to another domain.
	fired := map[string]bool{}
	consumed := packRows(events["consumed"])
	for _, pair := range consumed {
		id := pair["handlerId"].(string)
		once, ok := known[id]
		if !ok || len(pair) != 2 || pair["eventId"] == "" || fired[id] {
			return false
		}
		if once {
			fired[id] = true
		}
	}
	ids, _ := events["once"].([]any)
	for _, id := range ids {
		if !fired[id.(string)] {
			return false
		}
		delete(fired, id.(string))
	}
	return len(consumed) > 0 && len(fired) == 0
}
