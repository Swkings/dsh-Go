package tavern

// The original ordinary tool policy gives the host and the current group
// speaker a veto; a missing field never opts a chat into collection.
func cardAllowsTool(data fields, name string) bool {
	ext, present := data["extensions"]
	if !present {
		return true
	}
	current, ok := storyJSON(ext).(storyObject)
	if !ok {
		return false
	}
	for _, key := range []string{"dshgo", "tools", name} {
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

type ordinaryPolicy struct {
	remember, roll bool
}

func (run *modelTurn) ordinaryPolicy(actor string) (ordinaryPolicy, error) {
	var policy ordinaryPolicy
	if run.t.protectedBranch(run.parent) || run.packs != nil && run.packs.story != nil && run.packs.story.protected {
		return policy, nil
	}
	policy.remember, policy.roll = run.t.rememberEnabled(), run.t[0].RollEnabled
	run.lib.mu.Lock()
	defer run.lib.mu.Unlock()
	for _, id := range []string{run.host, actor} {
		dir, err := run.lib.directory(id)
		if err != nil {
			return ordinaryPolicy{}, err
		}
		card, _, err := run.lib.cardDefinitions(dir)
		if err != nil {
			return ordinaryPolicy{}, err
		}
		policy.remember = policy.remember && cardAllowsTool(card, "remember")
		policy.roll = policy.roll && cardAllowsTool(card, "roll")
		if id == actor || !policy.remember && !policy.roll {
			break
		}
	}
	return policy, nil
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
