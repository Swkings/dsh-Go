package tavern

import (
	"slices"
	"strconv"
)

func statePermission(node *stateSchema, actor, path string, deriving bool) storyObject {
	switch {
	case node.blocked:
		return storyIssue("unsupported_subtree", path, "This constrained subtree is not executable.")
	case !slices.Contains(node.allowed, actor):
		return storyIssue("permission", path, "The actor is not permitted to write this path.")
	case actor == "model" && node.hidden:
		return storyIssue("hidden", path, "The model cannot write hidden data.")
	case node.derived && !deriving:
		return storyIssue("derived", path, "Only derivation may write this value.")
	}
	return nil
}

// A container replacement or array shift can modify protected descendants.
// Compare presence independently from null and leave unchanged siblings alone.
func statePermissions(root *stateSchema, before, after any, actor string, deriving bool) storyObject {
	var visit func(*stateSchema, any, any, string, bool, bool) storyObject
	visit = func(node *stateSchema, old, value any, path string, oldExists, exists bool) storyObject {
		if oldExists == exists && stateSame(old, value, deriving) {
			return nil
		}
		if node == nil {
			if actor == "model" {
				return storyIssue("unknown_value", path, "The model cannot alter unknown preserved values.")
			}
			return nil
		}
		if err := statePermission(node, actor, path, deriving); err != nil {
			return err
		}
		a, _ := old.(storyObject)
		b, _ := value.(storyObject)
		for _, key := range storyKeys(a) {
			next, present := b[key]
			if err := visit(node.props[key], a[key], next, stateChild(path, key), true, present); err != nil {
				return err
			}
		}
		for _, key := range storyKeys(b) {
			if _, ok := a[key]; !ok {
				if err := visit(node.props[key], nil, b[key], stateChild(path, key), false, true); err != nil {
					return err
				}
			}
		}
		x, _ := old.([]any)
		y, _ := value.([]any)
		for i := 0; i < max(len(x), len(y)); i++ {
			var prev, next any
			if i < len(x) {
				prev = x[i]
			}
			if i < len(y) {
				next = y[i]
			}
			if err := visit(node.items, prev, next, stateChild(path, strconv.Itoa(i)), i < len(x), i < len(y)); err != nil {
				return err
			}
		}
		return nil
	}
	return visit(root, before, after, "", true, true)
}
