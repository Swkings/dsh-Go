package tavern

import "strconv"

type packStateRuleSource struct {
	bindingID string
	present   bool
	raw       any
}

func packRuleSource(id string, state storyObject) packStateRuleSource {
	raw, present := state["rules"]
	return packStateRuleSource{id, present, storyCopy(raw)}
}

// The effective list is for display. Validation and once identities retain
// each original declaration's index, even across invalid slots and overrides.
func (c *packStateComposition) mergeRules(state storyObject, sources []packStateRuleSource) {
	display := []any{}
	present := false
	for _, source := range sources {
		present = present || source.present
		rows, _ := source.raw.([]any)
		for index, raw := range rows {
			path := "/state/rules/" + strconv.Itoa(index)
			c.put("/state/rules/"+strconv.Itoa(len(display)), source.bindingID, path, false)
			display = append(display, raw)
			if row, ok := raw.(storyObject); ok && source.bindingID != "" {
				if _, explicit := row["id"].(string); !explicit {
					// Only this rule is ineligible. Siblings still own their slots.
					c.conflicts = append(c.conflicts, packStateIssue{"rule_identity_required", source.bindingID, path + "/id"})
				}
			}
		}
	}
	if present {
		if len(sources) == 1 {
			state["rules"] = storyCopy(sources[0].raw)
		} else {
			state["rules"] = storyCopy(display)
		}
	}
}

func (c *packStateComposition) compile(current bool, sources []packStateRuleSource) {
	if c.state == nil {
		return
	}
	state, ok := c.state.(storyObject)
	if !ok {
		c.issues = append(c.issues, packStateIssue{"state_shape", "", "/state"})
		return
	}
	if !current {
		c.issues = append(c.issues, packStateIssue{"state_version", "", "/state"})
		return
	}
	schema, present := state["schema"]
	if !present {
		return
	}
	var compiler stateSchemaCompiler
	c.root = compiler.compile(schema, "/schema", 0)
	diagnostic := func(issue storyObject) {
		path := "/state" + issue["path"].(string)
		field := c.owner(path)
		c.issues = append(c.issues, packStateIssue{
			issue["code"].(string), field.bindingID, field.sourcePath + path[len(field.path):],
		})
	}
	if compiler.limit != nil {
		c.root = nil
		diagnostic(compiler.limit)
	}
	for _, issue := range compiler.issues {
		diagnostic(issue.(storyObject))
	}
	if c.root == nil || c.root.blocked {
		return
	}
	c.executable = true
	var checks stateSession
	checks.annotations(state, "", "schema", "init", "rules", "pin", "summary", "depth", "role")
	for _, issue := range checks.Issues {
		diagnostic(issue.(storyObject))
	}
	remaining := 256
	for _, source := range sources {
		if source.present {
			remaining -= c.compileSourceRules(source, remaining)
		}
	}
}

func (c *packStateComposition) compileSourceRules(source packStateRuleSource, remaining int) int {
	issue := func(code, path string) {
		c.issues = append(c.issues, packStateIssue{code, source.bindingID, "/state" + path})
	}
	rows, ok := source.raw.([]any)
	if !ok {
		issue("rules_shape", "/rules")
		return 0
	}
	if len(rows) > 256 {
		issue("rules_limit", "/rules")
	}
	// Duplicates outside the shared executable prefix still disable every
	// matching ID within this source. Other sources count independently.
	counts := map[string]int{}
	for _, raw := range rows {
		row, _ := raw.(storyObject)
		if id, ok := row["id"].(string); ok {
			counts[id]++
		}
	}
	occurrences := map[string]int{}
	used := min(remaining, len(rows))
	for index, raw := range rows[:used] {
		row, _ := raw.(storyObject)
		path := "/rules/" + strconv.Itoa(index)
		rule, problem := compileStateRule(row, path, counts, occurrences)
		if problem != nil {
			issue(problem["code"].(string), problem["path"].(string))
			continue
		}
		rule.index = index
		id, explicit := row["id"].(string)
		c.rules = append(c.rules, packStateRule{
			stateRule: rule, bindingID: source.bindingID, sourcePath: "/state" + path,
			localID: id, eligible: source.bindingID == "" || explicit,
		})
		var checks stateSession
		checks.annotations(row, path, "id", "when", "once", "do")
		for _, raw := range checks.Issues {
			problem := raw.(storyObject)
			issue(problem["code"].(string), problem["path"].(string))
		}
	}
	if remaining < 256 && len(rows) > remaining {
		issue("rules_composition_limit", "/rules")
	}
	return used
}
