package tavern

import "path/filepath"

// The ordinary director projection intentionally drops protected definitions.
// Read these only for the local panel, without widening the planner's input.
func (l *Library) secretPanel(path string, t tree, declared bool) (storyObject, error) {
	history := t.secretHistory(t.leaf())
	if !declared && history == nil {
		return nil, nil
	}
	summary := secretInspection{issues: []string{}}
	if declared {
		_, own, err := l.cardDefinitions(filepath.Dir(path))
		if err != nil {
			return nil, err
		}
		_, sources, err := l.packDefinitions(path)
		if err != nil {
			return nil, err
		}
		card, _ := storyJSON(encoded(own)).(storyObject)
		summary.inspectSources(card, sources)
	}
	if history != nil && !history.Valid {
		summary.issues = append(summary.issues, "secret_ledger_unavailable")
	}
	view := storyObject{
		"declared": declared, "valid": summary.valid, "slots": summary.slots, "issues": summary.issues,
		"history": history != nil, "historyValid": history != nil && history.Valid, "bindings": 0,
	}
	if history != nil && history.Valid {
		view["bindings"] = history.Bindings
	}
	return view, nil
}

func (s *secretInspection) inspectSources(card storyObject, sources []packDefinitionSource) {
	director, _ := card["director"].(storyObject)
	raw, version := director["secretSlots"], storyDefault(card, "v", 1)
	for _, source := range sources {
		ext, _ := source.manifest["dshgo"].(storyObject)
		if value, ok := ext["director"]; ok {
			d, ok := value.(storyObject)
			if !ok {
				s.issue("secret_source_unavailable")
				return
			}
			if slots, present := d["secretSlots"]; present {
				raw, version = slots, storyDefault(ext, "v", 1)
			}
		}
	}
	// An explicit null in a later source cannot lift protection. There is
	// no current policy against which to inspect the older declaration.
	if raw == nil {
		s.issue("secret_source_unavailable")
		return
	}
	s.inspect(raw, version, composePackState(card, sources))
}
