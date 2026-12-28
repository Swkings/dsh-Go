package tavern

func packDefinitionIssues(manifest storyObject) []any {
	raw, ok := manifest["dshgo"]
	if !ok {
		return []any{}
	}
	ext, ok := raw.(storyObject)
	if !ok {
		return []any{storyIssue("dshgo_shape", "", "Expected a declarations object.")}
	}
	version, present := ext["v"]
	if !present {
		version = 1
	}
	var problems []any
	if !storyVersionOne(version) {
		problems = append(problems, storyIssue("dshgo_version", "/v", "Unsupported extension version."))
	}
	if value, ok := ext["state"]; ok {
		if def, ok := value.(storyObject); ok {
			var compiler stateSchemaCompiler
			if schema, has := def["schema"]; has {
				compiler.compile(schema, "/state/schema", 0)
				problems = append(problems, compiler.issues...)
				if compiler.limit != nil {
					problems = append(problems, compiler.limit)
				}
			}
			var s stateSession
			s.compileRules(def)
			problems = append(problems, s.Issues...)
		} else {
			problems = append(problems, storyIssue("state_shape", "/state", "Invalid state declaration."))
		}
	}
	if story := parseStory(ext["story"], version); story != nil {
		problems = append(problems, story.issues...)
	}
	if raw, ok := ext["director"]; ok {
		d, ok := raw.(storyObject)
		if !ok {
			problems = append(problems, storyIssue("director_shape", "/director", "Invalid director declaration."))
		}
		if d["eventRules"] != nil {
			problems = append(problems, parseEventDefinition(d["eventRules"], version).issues...)
		}
		if d["secretSlots"] != nil {
			problems = append(problems, storyIssue("director_protected", "/director/secretSlots", "Protected declarations cannot be activated."))
		}
	}
	return problems
}
