package tavern

import (
	"crypto/rand"
	"errors"
	"strings"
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
func (run *modelTurn) settleState(child int) error {
	t := run.t
	if t[0].StateDisabled {
		return nil
	}
	definition, err := run.lib.stateDefinition(strings.TrimSuffix(run.path, ".tree"))
	if err != nil || definition == nil {
		return err
	}
	saved := t.storyState(child)
	if saved["dshgoPackDefinitionConfigId"] != nil || t.protectedBranch(child) {
		return nil
	}
	vars, _ := storyJSON(saved["messageVariables"]).(storyObject)
	if vars == nil && saved["messageVariables"] != nil {
		return nil
	}
	value, exists := vars["dshgo"]
	runtime, hasRuntime := saved["dshgoStateRuntime"]
	result := applyState(definition, value, exists, storyJSON(runtime), hasRuntime, nil, "model")
	if !result.Applied {
		return nil
	}
	invocation := rand.Text()
	saveStateResult(saved, result, invocation)
	return t[child].writeState(saved, result, invocation)
}
