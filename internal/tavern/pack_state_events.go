package tavern

import (
	"maps"
	"slices"
	"strings"
)

// A replacement may hide the very constraint that made the old value
// private. Inspect original declarations as well as the effective schema.
func publicEventPatch(node any) bool {
	var compiler stateSchemaCompiler
	root := compiler.compile(node, "/schema", 0)
	return compiler.limit == nil && ordinaryEventState(root)
}

// Only the card or one binding can own the root, initialization and summary.
// A child override retains its winner and all displaced sources in order.
func (s packStateSnapshot) eventOwners(state packStateComposition) map[string][]string {
	const schema = "/state/schema"
	owners := map[string][]string{}
	overrides := false
	for _, field := range state.fields {
		if field.path != schema && !strings.HasPrefix(field.path, schema+"/") {
			continue
		}
		overrides = overrides || len(field.shadowed) != 0
		owners[field.path] = append([]string{field.bindingID}, field.shadowed...)
	}
	root := owners[schema]
	if len(root) != 1 || (root[0] == "") != (s.Host != nil) {
		return nil
	}
	if overrides && s.Host != nil {
		host, _ := storyJSON(s.Host).(storyObject)
		if !publicEventPatch(host["schema"]) {
			return nil
		}
	}
	for _, row := range s.Bindings {
		own, _ := storyJSON(row.State).(storyObject)
		patches := packRows(storyJSON(row.SchemaPatches))
		if overrides {
			for _, patch := range patches {
				if !publicEventPatch(patch["node"]) {
					return nil
				}
				// An explicit parent patch removes lower child paths from
				// fieldSources. Keep the original paths for branch adoption.
				path := "/schemaPatches" + patch["path"].(string)
				owners[path] = append(owners[path], row.BindingID)
			}
		}
		if row.BindingID != root[0] {
			for key := range own {
				if key != "rules" {
					return nil
				}
			}
			continue
		}
		// Compare against the original root patch, before child fields
		// from later declarations were attached to the effective schema.
		if raw, declared := own["schema"]; declared {
			if len(patches) != 1 || patches[0]["path"] != "" || !stateEqual(raw, patches[0]["node"]) {
				return nil
			}
		}
	}
	return owners
}

func (s packStateSnapshot) compileStateEvents(state packStateComposition, active packRuleSources, story *storyDefinition) *packEventComposition {
	if story != nil && len(story.acts) == 0 || !ordinaryEventState(state.root) || s.eventOwners(state) == nil {
		return nil
	}
	c := packEventComposition{present: true, root: state.root, hostState: state.state.(storyObject), story: story}
	count := 0
	reserved := map[string]bool{"group.speaker": true}
	for _, row := range s.Bindings {
		if row.EventRules != nil && !c.addPackRegistry(storyJSON(row.EventRules), active[row.BindingID], reserved, &count) {
			return nil
		}
	}
	if len(c.handlers) == 0 {
		return nil
	}
	return &c
}

func (cfg *packStateConfig) nativeEvents() *packEventConfig {
	if cfg == nil || cfg.events == nil {
		return nil
	}
	c := *cfg.events
	c.native = cfg
	return &packEventConfig{composition: c}
}

func (cfg *packEventConfig) configID() string {
	if cfg.composition.native != nil {
		return cfg.composition.native.id
	}
	return cfg.snapshot.configID()
}

// Compatible versions may retain the value. A different binding, a hidden
// predecessor or a portable value without its original source cannot.
func (cfg *packStateConfig) sameEventState(previous *packStateConfig, saved fields) bool {
	a := previous.snapshot.eventOwners(previous.composition)
	b := cfg.snapshot.eventOwners(cfg.composition)
	if a == nil || !maps.EqualFunc(a, b, slices.Equal[[]string]) || !stateEqual(storyJSON(previous.snapshot.Host), storyJSON(cfg.snapshot.Host)) {
		return false
	}
	for id, prior := range previous.active {
		if next, ok := cfg.active[id]; ok && (prior.installedPackID != next.installedPackID || prior.onceEpoch > next.onceEpoch) {
			return false
		}
	}
	for _, candidate := range []*packStateConfig{previous, cfg} {
		if !ordinaryEventState(candidate.composition.root) {
			return false
		}
		// Progress must match both the saved definition and the one that
		// would evaluate the event's final state on this branch.
		c := packEventComposition{hostState: candidate.definition(), root: candidate.composition.root, story: candidate.story}
		if !c.validHostValue(saved) {
			return false
		}
	}
	return true
}
