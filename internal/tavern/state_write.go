package tavern

import (
	"slices"
	"strconv"
)

func stateDefaults(node *stateSchema, value any) {
	if node.blocked {
		return
	}
	switch data := value.(type) {
	case storyObject:
		for key, child := range node.props {
			current, exists := data[key]
			if !exists && !child.blocked {
				if initial, ok := child.raw["default"]; ok {
					current = storyCopy(initial)
					data[key] = current
				}
			}
			stateDefaults(child, current)
		}
	case []any:
		if node.items != nil {
			for _, item := range data {
				stateDefaults(node.items, item)
			}
		}
	}
}

func stateInitial(root *stateSchema, raw storyObject) (any, bool, []any) {
	if root == nil || root.blocked {
		return nil, false, nil
	}
	value, ok := raw["init"]
	if !ok {
		value, ok = root.raw["default"]
	}
	if !ok {
		if !slices.Contains(root.types, "object") {
			return nil, false, []any{storyIssue("initial_missing", "", "The root has no init or default value.")}
		}
		value = storyObject{}
	}
	if !storyFinite(value) {
		return nil, false, []any{storyIssue("initial_json", "", "Initial values must be finite JSON.")}
	}
	value = storyCopy(value)
	stateDefaults(root, value)
	var result stateCandidate
	value = stateDerive(root, value, nil, true, &result)
	if len(result.Issues) > 0 {
		return nil, false, result.Issues
	}
	if issues := stateValidate(root, value); len(issues) > 0 {
		return nil, false, issues
	}
	return value, true, nil
}

func stateValidate(root *stateSchema, value any) []any {
	if !storyFinite(value) {
		return []any{storyIssue("value_json", "", "Values must be finite JSON.")}
	}
	return root.validate(value, "", nil)
}

type stateCandidate struct {
	Value, Direct, Conflict any
	Clamps, Issues          []any
	Derived                 [][]string
	Structural              []string
}

func (s *stateSession) write(actor string, operation any) stateCandidate {
	root, current, exists, baseline := s.root, s.Value, s.ValueExists, s.baseline
	result := stateCandidate{Value: current, Clamps: []any{}, Issues: []any{}}
	direct, err := result.apply(root, current, exists, baseline, actor, operation, s.plan)
	if err == nil {
		err = statePermissions(root, current, direct, actor, false)
	}
	if err != nil {
		result.Issues = append(result.Issues, err)
		return result
	}
	value := stateDerive(root, storyCopy(direct), baseline, false, &result)
	if len(result.Issues) > 0 {
		return result
	}
	if issues := stateValidate(root, value); len(issues) > 0 {
		result.Issues = append(issues, storyIssue("candidate_invalid", "", "The complete candidate does not satisfy the supported schema."))
		return result
	}
	if err := stateSteps(root, value, baseline); err != nil {
		result.Issues = append(result.Issues, err)
		return result
	}
	result.Value, result.Direct = value, direct
	return result
}

func (r *stateCandidate) apply(root *stateSchema, current any, exists bool, baseline any, actor string, operation any, plan stateToolPlan) (any, storyObject) {
	row, ok := operation.(storyObject)
	if !ok || !storyFinite(row) {
		return nil, storyIssue("operation_shape", "", "An operation must be a finite JSON object.")
	}
	op, _ := row["op"].(string)
	path, pathOK := row["path"].(string)
	_, whyOK := row["why"].(string)
	value, hasValue := row["value"]
	from, hasFrom := row["from"]
	size := 3
	if hasValue {
		size++
	}
	if hasFrom {
		size++
	}
	if !pathOK || !whyOK || !slices.Contains([]string{"set", "add", "push", "remove", "move"}, op) || len(row) != size || (op == "remove") == hasValue {
		return nil, storyIssue("operation_shape", "", "Operation requires exact op/path/why/value fields for its operation kind.")
	}
	tokens, err := stateTokens(path)
	if err != nil {
		return nil, err
	}
	old, present := stateLookup(current, tokens)
	if !exists {
		old, present = nil, false
	}
	if hasFrom && (!present || !stateEqual(old, from)) {
		r.Conflict = storyObject{"expected": storyCopy(from), "actualExists": present, "actual": storyCopy(old)}
	}
	if !exists && len(tokens) > 0 {
		return nil, storyIssue("value_missing", path, "The root must exist before editing a descendant.")
	}
	node := stateSchemaAt(root, tokens, current)
	if node == nil {
		return nil, storyIssue("unknown_path", path, "The target must have a defined schema path.")
	}
	if err = statePermission(node, actor, path, false); err != nil {
		return nil, err
	}
	if actor == "model" && (!plan.allows(op, path) || !stateModelOperationAllowed(node, op, old)) {
		return nil, storyIssue("model_capability", path, "The captured strict capability set does not include this operation.")
	}
	candidate := storyCopy(current)
	switch op {
	case "set", "add":
		if actor == "model" && op == "set" && !stateModelValue(node, value) {
			return nil, storyIssue("model_value", path, "Value is outside the supported non-null strict branches.")
		}
		if op == "add" {
			if value, err = stateAdd(old, value, path); err != nil {
				return nil, err
			}
		}
		next, err := stateAssigned(node, storyCopy(value), tokens, baseline, false, r)
		if err != nil {
			return nil, err
		}
		return statePut(candidate, tokens, next, false)
	case "push":
		target, _ := stateLookup(candidate, tokens)
		array, ok := target.([]any)
		if !present || !ok || node.items == nil {
			return nil, storyIssue("push_array", path, "push requires an existing array and a defined items schema.")
		}
		if actor == "model" && !stateModelValue(node.items, value) {
			return nil, storyIssue("model_value", path, "New item is outside the supported non-null strict branches.")
		}
		item, err := stateAssigned(node.items, storyCopy(value), append(tokens, strconv.Itoa(len(array))), baseline, false, r)
		if err != nil {
			return nil, err
		}
		r.Structural = append(r.Structural, path)
		return statePut(candidate, tokens, append(array, item), false)
	case "remove":
		r.arrayParent(candidate, tokens)
		return stateRemove(candidate, tokens)
	default:
		return r.move(root, candidate, exists, actor, tokens, value)
	}
}

func (r *stateCandidate) arrayParent(candidate any, path []string) {
	if len(path) == 0 {
		return
	}
	parent := path[:len(path)-1]
	v, _ := stateLookup(candidate, parent)
	if _, ok := v.([]any); ok {
		r.Structural = append(r.Structural, statePointer(parent))
	}
}

func (r *stateCandidate) move(root *stateSchema, candidate any, exists bool, actor string, target []string, value any) (any, storyObject) {
	source, err := stateTokens(value)
	if err != nil {
		return nil, err
	}
	item, ok := stateLookup(candidate, source)
	if !ok || !exists {
		return nil, storyIssue("missing_source", statePointer(source), "Move source does not exist.")
	}
	node := stateSchemaAt(root, source, candidate)
	if node == nil {
		return nil, storyIssue("unknown_path", statePointer(source), "Move source must have a defined schema path.")
	}
	if err = statePermission(node, actor, statePointer(source), false); err != nil {
		return nil, err
	}
	if actor == "model" && !stateModelWhole(node, item) {
		return nil, storyIssue("model_capability", statePointer(source), "Move cannot remove protected or unknown source descendants.")
	}
	if slices.Equal(source, target) {
		return candidate, nil
	}
	if statePrefix(source, target) {
		return nil, storyIssue("move_ancestor", statePointer(target), "A source cannot move inside its own descendant.")
	}
	r.arrayParent(candidate, source)
	candidate, err = stateRemove(candidate, source)
	if err != nil {
		return nil, err
	}
	node = stateSchemaAt(root, target, candidate)
	if node == nil {
		return nil, storyIssue("unknown_path", statePointer(target), "Move destination has no schema after removal.")
	}
	if err = statePermission(node, actor, statePointer(target), false); err != nil {
		return nil, err
	}
	r.arrayParent(candidate, target)
	return statePut(candidate, target, item, true)
}
