package tavern

import (
	"slices"
	"strconv"
	"strings"
)

// Only called after compileStoryExpression validated the complete syntax.
// An unchosen conditional branch still contributes static dependencies.
func stateDependencies(expr any, deps [][]string) [][]string {
	switch v := expr.(type) {
	case []any:
		for _, item := range v {
			deps = stateDependencies(item, deps)
		}
	case storyObject:
		if len(v) != 1 {
			return deps
		}
		op, args := logicCall(v)
		if op == "var" {
			text := new(storyLogic).text(args[0])
			var tokens []string
			if text != "" {
				tokens = strings.Split(text, ".")
			}
			deps = append(deps, tokens)
			args = args[1:]
		}
		deps = stateDependencies(args, deps)
	}
	return deps
}

type stateInstance struct {
	node   *stateSchema
	tokens []string
	value  any
}

func stateWalk(root *stateSchema, value any, includeBlocked bool, visit func(stateInstance)) {
	var walk func(*stateSchema, any, []string)
	walk = func(node *stateSchema, v any, path []string) {
		if node == nil || node.blocked && !includeBlocked {
			return
		}
		visit(stateInstance{node, path, v})
		switch data := v.(type) {
		case storyObject:
			for _, key := range node.keys {
				walk(node.props[key], data[key], append(path[:len(path):len(path)], key))
			}
		case []any:
			if node.items != nil {
				for i, item := range data {
					walk(node.items, item, append(path[:len(path):len(path)], strconv.Itoa(i)))
				}
			}
		}
	}
	walk(root, value, nil)
}

func statePaths(root *stateSchema, raw storyObject, value any, exists bool) (hidden, pinned []string, issues []any) {
	hidden, pinned = []string{}, []string{}
	stateWalk(root, value, true, func(item stateInstance) {
		if item.node.hidden {
			hidden = append(hidden, statePointer(item.tokens))
		}
		if item.node.raw["x-dsh-pin"] == true {
			pinned = append(pinned, statePointer(item.tokens))
		}
	})
	if pins, ok := raw["pin"]; ok {
		list, ok := pins.([]any)
		if !ok {
			return hidden, pinned, []any{storyIssue("state_pin", "/pin", "pin must be an array of JSON Pointers.")}
		}
		for i, v := range list {
			path, err := stateTokens(v)
			if err != nil {
				issues = append(issues, err)
			} else if root == nil || stateSchemaAt(root, path, value) == nil {
				issues = append(issues, storyIssue("state_pin", "/pin/"+strconv.Itoa(i), "Pin does not identify a defined schema path."))
			} else if p := statePointer(path); !slices.Contains(pinned, p) {
				pinned = append(pinned, p)
			}
		}
	}
	return
}

func stateDependencyKnown(root *stateSchema, path []string, data any) bool {
	if stateSchemaAt(root, path, data) != nil {
		return true
	}
	n := len(path) - 1
	parent := stateSchemaAt(root, path[:n], data)
	if parent == nil {
		return false
	}
	str := slices.Contains(parent.types, "string")
	return path[n] == "length" && (str || slices.Contains(parent.types, "array")) || stateIndex(path[n]) >= 0 && str
}

func stateMissingArrayIndex(data any, path []string) bool {
	for _, key := range path {
		switch value := data.(type) {
		case []any:
			if key == "length" {
				return false
			}
			i := stateIndex(key)
			if i < 0 || i >= len(value) {
				return true
			}
			data = value[i]
		case storyObject:
			data = value[key]
		default:
			return false
		}
	}
	return false
}

func stateReady(root *stateSchema, data any, pending []stateInstance) (stateInstance, storyObject) {
	for _, item := range pending {
		wait := false
		for _, dep := range item.node.dependencies {
			if !stateDependencyKnown(root, dep, data) {
				return item, storyIssue("derive_dependency", statePointer(item.tokens), "Expression refers to an undefined schema path "+statePointer(dep)+".")
			}
			for _, producer := range pending {
				if statePrefix(dep, producer.tokens) || statePrefix(producer.tokens, dep) {
					wait = true
					break
				}
			}
		}
		for _, producer := range pending {
			if len(producer.tokens) < len(item.tokens) && statePrefix(producer.tokens, item.tokens) {
				wait = true
				break
			}
		}
		if !wait {
			for _, dep := range item.node.dependencies {
				if stateMissingArrayIndex(data, dep) {
					return item, storyIssue("derive_array_dependency", statePointer(item.tokens), "A referenced array index cannot be resolved in this candidate.")
				}
			}
			return item, nil
		}
	}
	return stateInstance{}, storyIssue("derive_cycle", "", "Derived instance dependencies contain a cycle.")
}

// A derived container can create new item producers. Rebuild the pending
// instances after each write so consumers see the completed descendants.
func stateDerive(root *stateSchema, candidate, baseline any, initial bool, result *stateCandidate) any {
	done := map[string]bool{}
	for {
		var pending []stateInstance
		stateWalk(root, candidate, false, func(item stateInstance) {
			if item.node.derived && !done[statePointer(item.tokens)] {
				pending = append(pending, item)
			}
		})
		if len(pending) == 0 {
			return candidate
		}
		item, err := stateReady(root, candidate, pending)
		if err != nil {
			result.Issues = append(result.Issues, err)
			return nil
		}
		path := statePointer(item.tokens)
		if err = statePermission(item.node, "rules", path, true); err != nil {
			result.Issues = append(result.Issues, err)
			return nil
		}
		value, problems := evaluateStoryExpression(item.node.raw["x-dsh-derive"], candidate)
		if len(problems) > 0 {
			problems[0]["path"] = item.node.derivePath
			result.Issues = append(result.Issues, problems[0])
			return nil
		}
		done[path] = true
		if old, exists := stateLookup(candidate, item.tokens); exists && stateSame(old, value, true) {
			continue
		}
		value, err = stateAssigned(item.node, value, item.tokens, baseline, initial, result)
		if err != nil {
			result.Issues = append(result.Issues, err)
			return nil
		}
		before := storyCopy(candidate)
		candidate, err = statePut(candidate, item.tokens, value, false)
		if err == nil {
			err = statePermissions(root, before, candidate, "rules", true)
		}
		if err != nil {
			result.Issues = append(result.Issues, err)
			return nil
		}
		if !stateEqual(before, candidate) {
			result.Derived = append(result.Derived, item.tokens)
		}
	}
}
