package tavern

import (
	"slices"
	"testing"
)

func TestPackStateSchemaReplacement(t *testing.T) {
	host := storyFixture(t, `{"state":{
		"schema":{"type":"object","required":["branch"],"additionalProperties":false,
			"x-dsh-by":["user"],"x-dsh-hidden":true,"properties":{
				"branch":{"type":"object","properties":{"old":{"type":"number"},"kept":{"type":"string"}}},
				"blank":{"type":"object"}}},
		"init":{"branch":{"old":1,"kept":"original"},"blank":{}}}}`)
	low := packDefinitionSource{"low", storyFixture(t, `{"schemaPatches":[
		{"path":"/branch/old","node":{"type":"integer","minimum":0}}]}`)}
	parent := packDefinitionSource{"parent", storyFixture(t, `{"schemaPatches":[
		{"path":"/branch","node":{"type":"object","required":["leaf"],"additionalProperties":false,
			"properties":{"leaf":{"type":"integer","maximum":8}}}}]}`)}
	child := packDefinitionSource{"child", storyFixture(t, `{"schemaPatches":[
		{"path":"/branch/leaf","node":{"type":"number","minimum":-2,"x-dsh-by":["model"]}},
		{"path":"/new","node":{"type":"boolean"}}]}`)}
	before := storyCopy(host)
	result := composePackState(host, []packDefinitionSource{low, parent, child})
	if !result.present || !result.eligible || !result.executable || len(result.conflicts)+len(result.issues) != 0 {
		t.Fatal(result.conflicts, result.issues)
	}
	root := result.root
	branch := root.props["branch"]
	if len(branch.props) != 1 || len(root.props) != 3 ||
		!stateEqual(branch.props["leaf"].raw, storyFixture(t, `{"type":"number","minimum":-2,"x-dsh-by":["model"]}`)) ||
		!branch.closed || !root.closed || !branch.props["leaf"].hidden || len(branch.props["leaf"].allowed) != 0 {
		t.Fatal("subtree replacement or ancestor restrictions changed")
	}
	initial := result.state.(storyObject)["init"]
	if !stateEqual(initial, host["state"].(storyObject)["init"]) || len(stateValidate(root, initial)) == 0 {
		t.Fatal("composition must not repair an original value or initialize a new one")
	}
	path := "/state/schema/properties/branch"
	trace := result.owner(path)
	if trace.bindingID != "parent" || trace.sourcePath != "/schemaPatches/0/node" || !slices.Equal(trace.shadowed, []string{"", "low"}) {
		t.Fatal("lost parent replacement history", trace)
	}
	leaf := result.owner(path + "/properties/leaf")
	if leaf.bindingID != "child" || !slices.Equal(leaf.shadowed, []string{"parent"}) ||
		len(result.owner("/state/schema/properties/new").shadowed) != 0 {
		t.Fatal("incorrect inherited provenance", leaf)
	}
	failed := packDefinitionSource{"bad", storyFixture(t, `{"schemaPatches":[
		{"path":"/blank/missing/child","node":{"type":"string"}}]}`)}
	bad := composePackState(host, []packDefinitionSource{low, parent, child, failed})
	if bad.eligible || !bad.executable || !stateEqual(bad.state, result.state) ||
		!slices.Equal(bad.conflicts, []packStateIssue{{"schema_parent", "bad", "/schemaPatches/0/path"}}) {
		t.Fatal("an invalid path mutated or disabled the native schema", bad.conflicts)
	}
	root.raw["changed"] = true
	branch.props["leaf"].raw["changed"] = true
	if !stateEqual(before, host) || child.manifest["schemaPatches"].([]any)[0].(storyObject)["node"].(storyObject)["changed"] != nil {
		t.Fatal("the inspection shared mutable data with a source")
	}
}

func TestPackStateSchemaPaths(t *testing.T) {
	root := packDefinitionSource{"base", storyFixture(t, `{"schemaPatches":[{"path":"","node":{
		"properties":{"a/b~":{"type":["null","object"]},"bad":{"type":["object","integer"]},
			"array":{"type":"array"},"branch":{"type":"object"},"":{"type":"object"}}}}]}`)}
	raw := storyFixture(t, `{"schemaPatches":[
		{"path":"/a~1b~0/leaf","node":{"x-dsh-hidden":"bad"}},
		{"path":"//ok","node":{"type":"integer"}},
		{"path":"/bad/x","node":{}},{"path":"/array/0","node":{}},{"path":"/branch/x/y","node":{}}]}`)
	result := composePackState(nil, []packDefinitionSource{root, {"child", raw}})
	if result.eligible || !result.executable || len(result.conflicts) != 3 || result.root.props[""].props["ok"] == nil ||
		!result.root.props["a/b~"].props["leaf"].blocked || len(result.root.props["branch"].props) != 0 ||
		!slices.Equal(result.issues, []packStateIssue{{"schema_hidden", "child", "/schemaPatches/0/node/x-dsh-hidden"}}) {
		t.Fatal("pointer traversal or diagnostic origin", result.conflicts, result.issues)
	}
	for _, conflict := range result.conflicts {
		if conflict.code != "schema_parent" {
			t.Fatal(conflict)
		}
	}
	invalid := packDefinitionSource{"broken", storyFixture(t, `{"schemaPatches":[
		{"path":"/ok","node":{}},{"path":"/bad~2","node":{}},{"path":"/missing"},
		{"path":"/x/y","node":{}},{"path":"/x","node":{}},{"path":"/ok/y","node":{}},
		{"path":"","node":{}}]}`)}
	before := composePackState(nil, []packDefinitionSource{root})
	after := composePackState(nil, []packDefinitionSource{root, invalid})
	if after.eligible || !stateEqual(before.state, after.state) || !slices.Equal(after.conflicts, []packStateIssue{
		{"schema_patch_shape", "broken", "/schemaPatches/1"},
		{"schema_patch_shape", "broken", "/schemaPatches/2"},
		{"schema_patch_overlap", "broken", "/schemaPatches/4/path"},
		{"schema_patch_overlap", "broken", "/schemaPatches/5/path"},
		{"schema_patch_overlap", "broken", "/schemaPatches/6/path"},
	}) {
		t.Fatal("malformed patch list was partially applied", after.conflicts)
	}
}

func TestPackStateSchemaDeclarationPresence(t *testing.T) {
	if c := composePackState(nil, nil); c.present || c.executable || !c.eligible || c.state != nil {
		t.Fatal("absent state")
	}
	if c := composePackState(storyObject{"state": nil}, nil); !c.present || c.executable || c.eligible ||
		len(c.issues) != 0 || !slices.Equal(c.conflicts, []packStateIssue{{"state_source_shape", "", "/state"}}) {
		t.Fatal("null state", c.issues, c.conflicts)
	}
	host := storyFixture(t, `{"state":{"schema":{"type":"object"},"init":{"kept":false},"role":"user"}}`)
	c := composePackState(host, []packDefinitionSource{
		{"null", storyFixture(t, `{"dshgo":{"state":null},"schemaPatches":[{"path":"","node":null}]}`)},
		{"unrooted", storyFixture(t, `{"dshgo":{"state":{"schema":{"type":"string"},"role":null,"init":{"next":true}}}}`)},
	})
	expected := storyFixture(t, `{"schema":{"type":"object"},"init":{"next":true},"role":null}`)
	if c.eligible || !c.executable || !stateEqual(c.state, expected) ||
		!slices.Equal(c.conflicts, []packStateIssue{{"state_source_shape", "null", "/state"}, {"schema_roots_required", "unrooted", "/state/schema"}}) {
		t.Fatal("pack schema was inferred or a malformed carrier contributed patches", c.conflicts)
	}
	root := packDefinitionSource{"null-root", storyFixture(t, `{"schemaPatches":[{"path":"","node":null}]}`)}
	if got := composePackState(host, []packDefinitionSource{root}); !got.eligible || got.executable ||
		!slices.Equal(got.issues, []packStateIssue{{"schema_shape", "null-root", "/schemaPatches/0/node"}}) {
		t.Fatal("null patch value was treated as absent", got.issues)
	}
	if got := composePackState(storyObject{"v": 2, "state": host["state"]}, nil); got.eligible || got.executable ||
		!slices.Equal(got.issues, []packStateIssue{{"state_version", "", "/state"}}) {
		t.Fatal("future host declaration", got.issues)
	}
}
