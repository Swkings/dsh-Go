package tavern

import (
	"crypto/rand"
	"errors"
)

func (l *Library) stateDefinition(path string) (storyObject, error) {
	card, _, err := l.directorCard(path)
	if errors.Is(err, errDirectorProtected) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if version := card["storyVersion"]; version != nil && !storyVersionOne(storyJSON(version)) {
		return nil, nil
	}
	definition, _ := storyJSON(card["stateDefinition"]).(storyObject)
	if _, ok := definition["schema"]; !ok {
		return nil, nil
	}
	return definition, nil
}

// New greeting candidates share the same initial definition. Reading a
// legacy chat never backfills defaults or marks rules fired.
func (l *Library) initializeGreetings(path string, t tree) error {
	if len(t) == 1 {
		return nil
	}
	definition, err := l.stateDefinition(path)
	if err != nil || definition == nil {
		return err
	}
	var compiler stateSchemaCompiler
	root := compiler.compile(definition["schema"], "/schema", 0)
	if compiler.limit != nil {
		return nil
	}
	initial, available, _ := stateInitial(root, definition)
	if !available {
		return nil
	}
	snapshot := fields{"messageVariables": encoded(storyObject{"dshgo": initial})}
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
	runs := p.applyTools(normal)
	ruleStart := len(p.session.Receipts)
	var result stateResult
	if normal {
		result = p.session.finish(true)
	}
	runs.record(t, child, result, ruleStart, normal)
	if !result.Applied {
		return nil
	}
	p.consume(result)
	invocation := rand.Text()
	saveStateResult(p.saved, result, invocation)
	return t[child].writeState(p.saved, result, invocation)
}
