package tavern

import (
	"errors"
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
	roll       *rollTurn
	remember   bool
	packEvents *packEventTurn
	events     *eventTurn
	config     *packStateConfig
	session    *stateSession
	calls      *stateToolCalls
	saved      fields
	slots      []promptSlot
	pending    map[string]*literalPrompt
}

func (p *stateTurn) hasSession() bool { return p != nil && p.session != nil }

func (run *modelTurn) prepareState(generation string) (*stateTurn, error) {
	header := run.t[0]
	directing := header.Director != nil && header.Director.Enabled
	if generation == "impersonate" || header.StateDisabled && !directing {
		return nil, nil
	}
	if run.packs != nil && run.packs.story != nil && run.packs.story.protected {
		return nil, nil
	}
	card, _, err := run.lib.directorCard(strings.TrimSuffix(run.path, ".tree"))
	if errors.Is(err, errDirectorProtected) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	saved := run.t.storyState(run.parent)
	if run.t.protectedBranch(run.parent) {
		return nil, nil
	}
	p := &stateTurn{saved: saved}
	if run.packs != nil {
		if cfg := run.packs.state.onBranch(run.t, saved); cfg != nil {
			if header.StateDisabled {
				return nil, nil
			}
			previous, ok := run.t.savedPackState(run.parent)
			if !ok || !cfg.permits(previous, saved, run.parent == 0 && run.t.leaf() == 0) {
				return nil, nil
			}
			p.config = cfg
			p.addSession(startPackStateSession(cfg.composition, cfg.active, saved), cfg.definition())
			if p.session == nil {
				return nil, nil
			}
			if directing && cfg.events != nil {
				p.packEvents = run.preparePackEvents(p)
			}
			return p, nil
		}
	}
	plain := saved[packConfigKey] == nil || run.t.eventHostState(run.parent, card, saved)
	if plain && !header.StateDisabled {
		if d := cardStateDefinition(card); d != nil {
			p.prepareSession(d)
		}
	}
	if directing && run.packs != nil && run.packs.events != nil {
		if p.packEvents = run.preparePackEvents(p); p.packEvents != nil {
			return p, nil
		}
	}
	if !plain {
		return nil, nil
	}
	if directing {
		p.prepareEvents(card, run.replyPlan())
	}
	if p.session == nil && p.events == nil {
		return nil, nil
	}
	return p, nil
}

func (p *stateTurn) prepareSession(definition storyObject) {
	vars, _ := storyJSON(p.saved["messageVariables"]).(storyObject)
	if vars == nil && p.saved["messageVariables"] != nil {
		return
	}
	value, exists := vars["dshgo"]
	raw, ok := p.saved["dshgoStateRuntime"]
	p.addSession(startStateSession(definition, value, exists, storyJSON(raw), ok), definition)
}

func (p *stateTurn) addSession(session *stateSession, definition storyObject) {
	if session.readOnly {
		return
	}
	p.session = session
	summary, role, depth, issues := stateSummary(session.root, definition, session.Value, session.ValueExists)
	session.Issues = append(session.Issues, issues...)
	if text := trimWorldSpace(summary); text != "" {
		p.slots = append(p.slots, promptSlot{Role: role, Content: text, Depth: depth, Order: 200, literal: &literalPrompt{}})
	}
	ledger, _ := session.Runtime.(storyObject)
	prompts, _ := ledger["pendingPrompts"].([]any)
	p.pending = map[string]*literalPrompt{}
	for _, item := range prompts {
		row := item.(storyObject)
		if !session.acceptsPrompt(row) {
			continue
		}
		if text := trimWorldSpace(row["text"].(string)); text != "" {
			literal := &literalPrompt{optional: true}
			p.pending[row["id"].(string)] = literal
			p.slots = append(p.slots, promptSlot{Role: "system", Content: text, Depth: 1, Order: 201, literal: literal})
		}
	}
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
