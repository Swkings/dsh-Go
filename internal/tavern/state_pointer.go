package tavern

import (
	"slices"
	"strconv"
	"strings"
)

func stateTokens(raw any) ([]string, storyObject) {
	p, ok := raw.(string)
	if !ok || p != "" && p[0] != '/' {
		return nil, storyIssue("pointer", "", "JSON Pointer must be empty or start with /.")
	}
	if p == "" {
		return []string{}, nil
	}
	path := strings.Split(p[1:], "/")
	for i, token := range path {
		for j := 0; j < len(token); j++ {
			if token[j] != '~' {
				continue
			}
			j++
			if j == len(token) || token[j] != '0' && token[j] != '1' {
				return nil, storyIssue("pointer_escape", p, "Only ~0 and ~1 are JSON Pointer escapes.")
			}
		}
		path[i] = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
	}
	return path, nil
}

func statePointer(path []string) string {
	var b strings.Builder
	for _, token := range path {
		b.WriteByte('/')
		b.WriteString(stateEscapes.Replace(token))
	}
	return b.String()
}

func statePrefix(a, b []string) bool { return len(a) <= len(b) && slices.Equal(a, b[:len(a)]) }

func stateIndex(token string) int {
	i, err := strconv.Atoi(token)
	if err != nil || i < 0 || strconv.Itoa(i) != token {
		return -1
	}
	return i
}

func stateLookup(root any, path []string) (any, bool) {
	for _, token := range path {
		switch v := root.(type) {
		case storyObject:
			var ok bool
			if root, ok = v[token]; !ok {
				return nil, false
			}
		case []any:
			i := stateIndex(token)
			if i < 0 || i >= len(v) {
				return nil, false
			}
			root = v[i]
		default:
			return nil, false
		}
	}
	return root, true
}

// The caller owns a private candidate. Reattach a resized array to its
// parent, including the case where the document itself is the array.
func statePut(root any, path []string, value any, insert bool) (any, storyObject) {
	if len(path) == 0 {
		return value, nil
	}
	prefix, last := path[:len(path)-1], path[len(path)-1]
	parent, _ := stateLookup(root, prefix)
	switch v := parent.(type) {
	case storyObject:
		v[last] = value
	case []any:
		i := stateIndex(last)
		if insert && last == "-" {
			i = len(v)
		}
		if i < 0 || i > len(v) || !insert && i == len(v) {
			return nil, storyIssue("array_index", statePointer(path), "Array index is not available for this operation.")
		}
		if insert {
			return statePut(root, prefix, slices.Insert(v, i, value), false)
		}
		v[i] = value
	default:
		return nil, storyIssue("missing_parent", statePointer(path), "The immediate parent must already be a container.")
	}
	return root, nil
}

func stateRemove(root any, path []string) (any, storyObject) {
	if len(path) == 0 {
		return nil, storyIssue("remove_root", "", "The document root cannot be removed.")
	}
	if _, ok := stateLookup(root, path); !ok {
		return nil, storyIssue("missing_source", statePointer(path), "The value does not exist.")
	}
	prefix, last := path[:len(path)-1], path[len(path)-1]
	parent, _ := stateLookup(root, prefix)
	if v, ok := parent.([]any); ok {
		i := stateIndex(last)
		return statePut(root, prefix, slices.Delete(v, i, i+1), false)
	}
	delete(parent.(storyObject), last)
	return root, nil
}

func stateSchemaAt(node *stateSchema, path []string, data any) *stateSchema {
	for _, token := range path {
		_, array := data.([]any)
		if array || data == nil && slices.Contains(node.types, "array") && !slices.Contains(node.types, "object") {
			if stateIndex(token) < 0 && token != "-" {
				return nil
			}
			node = node.items
		} else {
			node = node.props[token]
		}
		if node == nil {
			return nil
		}
		data, _ = stateLookup(data, []string{token})
	}
	return node
}
