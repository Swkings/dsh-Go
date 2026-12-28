package tavern

import (
	"slices"
	"strings"
)

// Ledger identifiers are user data. Keep them separate from preset IDs and
// mark delivery by the actual row retained by the prompt assembler.
type literalPrompt struct {
	optional bool
	sent     bool
}

type stateTurn struct {
	definition         storyObject
	saved              fields
	value, runtime     any
	exists, hasRuntime bool
	slots              []promptSlot
	pending            map[string]*literalPrompt
	issues             []any
}

func (run *modelTurn) prepareState(generation string) (*stateTurn, error) {
	if generation == "impersonate" || run.t[0].StateDisabled {
		return nil, nil
	}
	definition, err := run.lib.stateDefinition(strings.TrimSuffix(run.path, ".tree"))
	if err != nil || definition == nil {
		return nil, err
	}
	saved := run.t.storyState(run.parent)
	if saved["dshgoPackDefinitionConfigId"] != nil || run.t.protectedBranch(run.parent) || !validStoryLedger(saved["dshgoStateRuntime"]) {
		return nil, nil
	}
	vars, _ := storyJSON(saved["messageVariables"]).(storyObject)
	if vars == nil && saved["messageVariables"] != nil {
		return nil, nil
	}
	var compiler stateSchemaCompiler
	root := compiler.compile(definition["schema"], "/schema", 0)
	if compiler.limit != nil || root.blocked {
		return nil, nil
	}
	p := &stateTurn{definition: definition, saved: saved}
	p.value, p.exists = vars["dshgo"]
	if !p.exists {
		p.value, p.exists, p.issues = stateInitial(root, definition)
	}
	summary, role, depth, issues := stateProjection(definition, p.value, p.exists)
	p.issues = append(p.issues, issues...)
	if text := trimWorldSpace(summary); text != "" {
		p.slots = append(p.slots, promptSlot{Role: role, Content: text, Depth: depth, Order: 200, literal: &literalPrompt{}})
	}
	raw, ok := saved["dshgoStateRuntime"]
	p.runtime, p.hasRuntime = storyJSON(raw), ok
	ledger, _ := p.runtime.(storyObject)
	prompts, _ := ledger["pendingPrompts"].([]any)
	p.pending = map[string]*literalPrompt{}
	for _, item := range prompts {
		row := item.(storyObject)
		if raw, ok := row["executionSource"]; ok {
			source, _ := raw.(storyObject)
			if source["kind"] != "legacy" {
				if source["kind"] != "pack" {
					p.issues = append(p.issues, storyIssue("state_prompt_source", "/dshgoStateRuntime/pendingPrompts", "Unsupported saved prompt source."))
				}
				continue
			}
		}
		if text := trimWorldSpace(row["text"].(string)); text != "" {
			literal := &literalPrompt{optional: true}
			p.pending[row["id"].(string)] = literal
			p.slots = append(p.slots, promptSlot{Role: "system", Content: text, Depth: 1, Order: 201, literal: literal})
		}
	}
	return p, nil
}

func (p *stateTurn) consume(result stateResult) {
	if len(p.pending) == 0 {
		return
	}
	ledger := result.Runtime.(storyObject)
	ledger["pendingPrompts"] = slices.DeleteFunc(ledger["pendingPrompts"].([]any), func(item any) bool {
		row := p.pending[item.(storyObject)["id"].(string)]
		return row != nil && row.sent
	})
}
