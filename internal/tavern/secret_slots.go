package tavern

import (
	"slices"
	"strings"
)

// The declaration is inspected, never captured. In particular neither a
// template nor its JSON Logic evaluation belongs in this read-only view.
type secretInspection struct {
	valid  bool
	slots  int
	issues []string
}

func (s *secretInspection) issue(code string) {
	if !slices.Contains(s.issues, code) {
		s.issues = append(s.issues, code)
	}
	if code != "secret_unknown" {
		s.valid = false
	}
}

func (s *secretInspection) annotations(obj storyObject, known ...string) {
	for key := range obj {
		if !slices.Contains(known, key) {
			s.issue("secret_unknown")
			return
		}
	}
}

// Like SecretDefinition.parse, one malformed member rejects the registry.
// An unreliable pointer also matters when the version itself is unsupported.
func (s *secretInspection) inspect(raw, version any, state packStateComposition) {
	registry, _ := raw.(storyObject)
	slots, ok := registry["slots"].([]any)
	s.valid = true
	if !ok {
		s.issue("secret_protection_unknown")
	}
	for _, row := range slots {
		item, _ := row.(storyObject)
		if _, issue := stateTokens(item["path"]); issue != nil {
			s.issue("secret_protection_unknown")
			break
		}
	}
	switch {
	case !storyVersionOne(version):
		s.issue("secret_version")
	case registry == nil || !storyFinite(raw):
		s.issue("secret_shape")
	case writeEventIdentity(&strings.Builder{}, raw) > 1<<20:
		s.issue("secret_size")
	case !storyVersionOne(registry["v"]):
		s.issue("secret_version")
	case !ok:
		s.issue("secret_slots")
	case len(slots) > 256:
		s.issue("secret_slots_limit")
	case !state.executable:
		s.issue("secret_state_definition")
	case !state.eligible:
		s.issue("secret_source_unavailable")
	default:
		ids, paths := map[string]bool{}, map[string]bool{}
		for _, row := range slots {
			item, _ := row.(storyObject)
			release, _ := item["release"].(storyObject)
			if code := checkSecretSlot(state.root, item, release, ids, paths); code != "" {
				s.issue(code)
				continue
			}
			s.annotations(item, "id", "path", "entityPath", "unbound", "bindWhen", "release")
			s.annotations(release, "id", "audience", "when", "template")
		}
		s.annotations(registry, "v", "slots")
		if s.valid {
			s.slots = len(slots)
		}
	}
}

func checkSecretSlot(node *stateSchema, item, release storyObject, ids, paths map[string]bool) string {
	if _, ok := item["bindWhen"]; !ok {
		return "secret_slot"
	}
	id, _ := item["id"].(string)
	path, _ := item["path"].(string)
	entity, _ := item["entityPath"].(string)
	if id == "" || path == "" || entity == "" {
		return "secret_slot_string"
	}
	tokens, issue := stateTokens(path)
	if issue != nil {
		return issue["code"].(string)
	}
	owner, issue := stateTokens(entity)
	if issue != nil {
		return issue["code"].(string)
	}
	if ids[id] {
		return "secret_duplicate_id"
	}
	ids[id] = true
	if paths[path] {
		return "secret_duplicate_path"
	}
	paths[path] = true
	if statePrefix(tokens, owner) || statePrefix(owner, tokens) {
		return "secret_entity_overlap"
	}
	for _, token := range tokens {
		if statePermission(node, "rules", "", false) != nil {
			return "secret_sink_permission"
		}
		if !slices.Contains(node.types, "object") || slices.Contains(node.types, "array") || node.props[token] == nil {
			return "secret_sink_path"
		}
		node = node.props[token]
	}
	if statePermission(node, "rules", "", false) != nil {
		return "secret_sink_permission"
	}
	if !node.hidden || !slices.Contains(node.types, "string") || slices.ContainsFunc(node.types, func(t string) bool { return t != "string" && t != "null" }) {
		return "secret_sink_type"
	}
	if stateEqual(item["unbound"], storyObject{"exists": true, "value": nil}) {
		if !slices.Contains(node.types, "null") {
			return "secret_unbound_null"
		}
	} else if !stateEqual(item["unbound"], storyObject{"exists": false}) {
		return "secret_unbound"
	}
	_, when := release["when"]
	_, template := release["template"].(string)
	if release["audience"] != "currentCharacter" || !when || !template {
		return "secret_release"
	}
	if id, _ := release["id"].(string); id == "" {
		return "secret_slot_string"
	}
	for _, expr := range []any{item["bindWhen"], release["when"]} {
		if issues := compileStoryExpression(expr); len(issues) > 0 {
			return issues[0]["code"].(string)
		}
	}
	return ""
}
