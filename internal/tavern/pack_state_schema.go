package tavern

import (
	"slices"
	"strconv"
	"strings"
)

// A structurally ineligible composition can still have a valid schema. A
// compiled root alone never grants permission to run rules or modify a chat.
type packStateComposition struct {
	present, eligible, executable bool
	state                         any
	root                          *stateSchema
	rules                         []packStateRule
	conflicts, issues             []packStateIssue
	fields                        []packStateField
}

// An empty binding ID denotes the host card.
type packStateIssue struct {
	code, bindingID, sourcePath string
}

type packStateField struct {
	path, bindingID, sourcePath string
	shadowed                    []string
}

type packStateRule struct {
	stateRule
	bindingID, sourcePath, localID string
	eligible                       bool
}

// Sources are active, eligible definition bindings in scope order.
func composePackState(host storyObject, sources []packDefinitionSource) packStateComposition {
	version, explicit := host["v"]
	current := !explicit || storyVersionOne(version)
	c := packStateComposition{eligible: current}
	raw, present := host["state"]
	c.present = present
	c.state = storyCopy(raw)
	state, _ := c.state.(storyObject)
	var lists []packStateRuleSource
	if present {
		c.put("/state", "", "/state", false)
		if state == nil {
			c.conflict("state_source_shape", "", "/state")
		} else {
			for _, key := range storyKeys(state) {
				path := stateChild("/state", key)
				c.put(path, "", path, false)
			}
			if current {
				lists = append(lists, packRuleSource("", state))
			}
		}
	}
	for _, source := range sources {
		id := source.bindingID
		ext, _ := source.manifest["dshgo"].(storyObject)
		value, hasState := ext["state"]
		declared, _ := value.(storyObject)
		patches, _ := source.manifest["schemaPatches"].([]any)
		c.present = c.present || hasState || len(patches) > 0
		if hasState && declared == nil {
			c.conflict("state_source_shape", id, "/state")
			continue
		}
		if state == nil {
			state = storyObject{}
		}
		if hasState {
			if _, ok := declared["schema"]; ok && len(patches) == 0 {
				c.conflict("schema_roots_required", id, "/state/schema")
			}
			for _, key := range storyKeys(declared) {
				if key == "schema" || key == "rules" {
					continue
				}
				_, replaced := state[key]
				state[key] = storyCopy(declared[key])
				path := stateChild("/state", key)
				c.put(path, id, path, replaced)
			}
			lists = append(lists, packRuleSource(id, declared))
		}
		c.patch(state, id, patches)
	}
	if c.present && state != nil {
		c.state = state
	}
	c.mergeRules(state, lists)
	c.compile(current, lists)
	return c
}

func (c *packStateComposition) conflict(code, bindingID, path string) {
	c.eligible = false
	c.conflicts = append(c.conflicts, packStateIssue{code, bindingID, path})
}

// An explicit parent replacement supersedes all lower child patches. A
// previously unpatched leaf inherits its nearest ancestor's source.
func (c *packStateComposition) put(path, id, sourcePath string, replaced bool) {
	field := packStateField{path: path, bindingID: id, sourcePath: sourcePath}
	if replaced {
		parent := c.owner(path)
		if parent.path != "" && parent.path != path {
			field.shadowed = append(field.shadowed, parent.bindingID)
		}
		kept := c.fields[:0]
		for _, old := range c.fields {
			if old.path != path && !strings.HasPrefix(old.path, path+"/") {
				kept = append(kept, old)
				continue
			}
			for _, prior := range append([]string{old.bindingID}, old.shadowed...) {
				if !slices.Contains(field.shadowed, prior) {
					field.shadowed = append(field.shadowed, prior)
				}
			}
		}
		c.fields = kept
	}
	c.fields = append(c.fields, field)
}

func (c *packStateComposition) owner(path string) packStateField {
	var best packStateField
	for _, field := range c.fields {
		if len(field.path) > len(best.path) && (field.path == path || strings.HasPrefix(path, field.path+"/")) {
			best = field
		}
	}
	return best
}

// An invalid patch list contributes nothing. Once the list is well-formed,
// an untraversable parent rejects only that patch.
func (c *packStateComposition) patch(state storyObject, id string, patches []any) {
	if len(patches) == 0 {
		return
	}
	paths := make([][]string, len(patches))
	// A true entry is an explicit root, false marks only a prefix. Compare
	// escaped pointer boundaries so a literal slash stays in its property.
	roots := map[string]bool{}
	before := len(c.conflicts)
	for i, raw := range patches {
		item, _ := raw.(storyObject)
		pointer, issue := stateTokens(item["path"])
		if _, ok := item["node"]; !ok || issue != nil {
			c.conflict("schema_patch_shape", id, "/schemaPatches/"+strconv.Itoa(i))
			continue
		}
		text := item["path"].(string)
		_, overlap := roots[text]
		for pos, ch := range text {
			if ch == '/' {
				if roots[text[:pos]] {
					overlap = true
				} else {
					roots[text[:pos]] = false
				}
			}
		}
		if overlap {
			c.conflict("schema_patch_overlap", id, "/schemaPatches/"+strconv.Itoa(i)+"/path")
		}
		roots[text] = true
		paths[i] = pointer
	}
	if len(c.conflicts) != before {
		return
	}
	for i, path := range paths {
		base := "/schemaPatches/" + strconv.Itoa(i)
		node := patches[i].(storyObject)["node"]
		target, key := state, "schema"
		field := "/state/schema"
		for j, token := range path {
			properties, ok := packStateProperties(target[key])
			if !ok {
				target = nil
				break
			}
			if properties == nil && j == len(path)-1 {
				properties = storyObject{}
				target[key].(storyObject)["properties"] = properties
			}
			target, key = properties, token
			field = stateChild(field+"/properties", token)
		}
		if target == nil {
			c.conflict("schema_parent", id, base+"/path")
			continue
		}
		_, replaced := target[key]
		target[key] = storyCopy(node)
		c.put(field, id, base+"/node", replaced)
	}
}

// Only object schemas (including nullable objects) admit child paths.
func packStateProperties(value any) (storyObject, bool) {
	node, _ := value.(storyObject)
	raw, explicit := node["properties"]
	props, ok := raw.(storyObject)
	if explicit && !ok {
		return nil, false
	}
	t, typed := node["type"]
	if !typed {
		_, items := node["items"]
		return props, explicit && !items
	}
	if t == "object" {
		return props, true
	}
	names, valid := stateNames(t, "object", "null")
	return props, valid && slices.Contains(names, "object") && stateDistinct(names)
}
