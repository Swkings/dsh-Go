package tavern

import (
	"crypto/rand"
	"errors"
	"maps"
)

func cardStateDefinition(card fields) storyObject {
	if version := card["storyVersion"]; version != nil && !storyVersionOne(storyJSON(version)) {
		return nil
	}
	definition, _ := storyJSON(card["stateDefinition"]).(storyObject)
	if _, ok := definition["schema"]; !ok {
		return nil
	}
	return definition
}

// New greeting candidates share the same initial definition. Reading a
// legacy chat never backfills defaults or marks rules fired.
func (l *Library) initializeGreetings(path string, t tree) error {
	if len(t) == 1 && t[0].Group == nil {
		return nil
	}
	card, _, err := l.directorCard(path)
	if errors.Is(err, errDirectorProtected) {
		return nil
	}
	if err != nil {
		return err
	}
	packs, sources, err := l.packDefinitions(path)
	if err != nil {
		return err
	}
	for _, source := range sources {
		if source.protected() {
			return nil
		}
	}
	definition := cardStateDefinition(card)
	cfg := t.currentPackState(card, packs, sources)
	var root *stateSchema
	if cfg != nil {
		if cfg.id == "" || t[0].StateDisabled {
			return nil
		}
		definition, root = cfg.definition(), cfg.composition.root
	} else {
		if definition == nil {
			return nil
		}
		var compiler stateSchemaCompiler
		root = compiler.compile(definition["schema"], "/schema", 0)
		if compiler.limit != nil {
			return nil
		}
	}
	initial, available, _ := stateInitial(root, definition)
	if !available {
		return nil
	}
	var meta fields
	vars := storyObject{}
	if t[0].Group != nil {
		// A group may have no greeting node to hold its initial state.
		meta = fields{}
		if !readObject(t[0].Row["chat_metadata"], &meta) || t[0].protected(meta) || meta[packConfigKey] != nil {
			return nil
		}
		if raw := meta["messageVariables"]; raw != nil {
			vars, _ = storyJSON(raw).(storyObject)
			if _, exists := vars["dshgo"]; vars == nil || exists {
				return nil
			}
		}
	}
	vars["dshgo"] = initial
	snapshot := fields{"messageVariables": encoded(vars)}
	cfg.adopt(t, snapshot)
	if meta != nil {
		maps.Copy(meta, snapshot)
		t[0].Row["chat_metadata"] = encoded(meta)
	}
	for _, n := range t[1:] {
		if err := n.putMacroState(snapshot); err != nil {
			return err
		}
	}
	return nil
}

// Settle declarative rules on a private candidate before evaluating story
// conditions. Only commit publishes the two state changes and the reply.
func (p *stateTurn) settle(t tree, child int, normal bool) error {
	return p.settleInvocation(t, child, normal, rand.Text())
}

func (p *stateTurn) settleInvocation(t tree, child int, normal bool, invocation string) error {
	applyEvents := func(session *stateSession) {
		if p.packEvents != nil {
			p.packEvents.apply(t[child].World, p.saved, invocation, session)
		} else {
			p.events.apply(session, invocation)
		}
	}
	accepted := true
	if p.session != nil {
		runs := p.applyTools(normal)
		ruleStart := len(p.session.Receipts)
		var result stateResult
		if normal {
			p.session.adoptPackWorld(t[child].World)
			result = p.session.finishTurn(true, applyEvents)
		}
		runs.record(t, child, result, ruleStart, normal)
		accepted = result.Applied
		if accepted {
			p.consume(result)
			p.config.adopt(t, p.saved)
			// A rule ledger already contains this turn's world timers. Do
			// not overwrite it later with the earlier world-only candidate.
			if result.PackRuntime != nil && t[child].World != nil {
				t[child].World.packRuntime = nil
			}
			saveStateResult(p.saved, result, invocation)
			if err := t[child].writeState(p.saved, result, invocation); err != nil {
				return err
			}
		}
	} else if normal {
		applyEvents(nil)
	}
	if p.packEvents != nil && normal {
		return p.packEvents.publish(t, child, p.saved, invocation, accepted)
	}
	if p.events != nil && normal {
		return p.events.publish(t, child, invocation, accepted)
	}
	return nil
}
