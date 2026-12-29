package tavern

// The original ordinary tool policy gives the host and the current group
// speaker a veto; a missing field never opts a chat into collection.
func cardAllowsRemember(data fields) bool {
	ext, present := data["extensions"]
	if !present {
		return true
	}
	current, ok := storyJSON(ext).(storyObject)
	if !ok {
		return false
	}
	for _, key := range []string{"dshgo", "tools", "remember"} {
		child, declared := current[key]
		if !declared {
			return true
		}
		current, ok = child.(storyObject)
		if !ok {
			return false
		}
		if key == "dshgo" {
			if v, ok := storyInt(storyDefault(current, "v", 1)); !ok || v != 1 {
				return false
			}
			director, _ := current["director"].(storyObject)
			if director["secretSlots"] != nil {
				return false
			}
		}
	}
	disabled, declared := current["disabled"]
	return !declared || disabled == false
}

func (run *modelTurn) canRemember(actor string) (bool, error) {
	if !run.t.rememberEnabled() || run.t.protectedBranch(run.parent) ||
		run.packs != nil && run.packs.story != nil && run.packs.story.protected {
		return false, nil
	}
	run.lib.mu.Lock()
	defer run.lib.mu.Unlock()
	for _, id := range []string{run.host, actor} {
		dir, err := run.lib.directory(id)
		if err != nil {
			return false, err
		}
		card, _, err := run.lib.cardDefinitions(dir)
		if err != nil {
			return false, err
		}
		if !cardAllowsRemember(card) {
			return false, nil
		}
		if id == actor {
			break
		}
	}
	return true, nil
}

func rememberTool() storyObject {
	keywords := storyObject{"type": "array", "minItems": 1, "maxItems": 16,
		"items": storyObject{"type": "string", "minLength": 1, "maxLength": 128}}
	params := stateToolObject(storyObject{
		"text":     storyObject{"type": "string", "minLength": 1, "maxLength": 4096},
		"keywords": keywords,
	}, "text", "keywords")
	return storyObject{"type": "function", "function": storyObject{
		"name": "remember", "strict": false,
		"description": "Propose a memory bound to the final reply; it is not committed before that reply succeeds.",
		"parameters":  params,
	}}
}
