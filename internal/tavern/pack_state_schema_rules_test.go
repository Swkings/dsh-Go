package tavern

import (
	"slices"
	"strings"
	"testing"
)

func TestPackStateSchemaRuleSources(t *testing.T) {
	host := storyFixture(t, `{"state":{"schema":{"type":"object"},"rules":[
		{"id":"shared","when":true,"do":[]},{"id":"","when":true,"do":[]},{"when":true,"do":[]}]}}`)
	borrowed := packDefinitionSource{"borrowed", storyFixture(t, `{"dshgo":{"v":1.0,"state":{"rules":[
		{"id":"shared","when":true,"once":true,"do":[{"type":"notice","text":"original"}]}]}}}`)}
	third := packDefinitionSource{"third", storyFixture(t, `{"dshgo":{"state":{"rules":[
		null,{"when":true,"do":[]},{"id":"shared","when":true,"do":[],"extra":true},
		{"id":"invalid","when":true,"do":[{"type":"script"}]}]}}}`)}
	c := composePackState(host, []packDefinitionSource{borrowed, third})
	if !c.present || !c.eligible || !c.executable || len(c.rules) != 6 || !slices.Equal(c.conflicts, []packStateIssue{
		{"rule_identity_required", "third", "/state/rules/1/id"},
	}) || !slices.Equal(c.issues, []packStateIssue{
		{"rule_shape", "third", "/state/rules/0"},
		{"rule_unknown", "third", "/state/rules/2/extra"},
		{"rule_action", "third", "/state/rules/3/do/0"},
	}) {
		t.Fatal("source-local rule validation", c.conflicts, c.issues)
	}
	r := c.rules
	if r[0].key != "id:shared" || r[1].key != "id:" || !r[1].eligible || !strings.HasPrefix(r[2].key, "auto:") ||
		!r[2].eligible || r[3].bindingID != "borrowed" || !r[3].once || r[3].key != r[0].key || r[3].index != 0 ||
		r[4].eligible || r[4].key != r[2].key || r[5].key != r[0].key || r[5].localID != "shared" ||
		!r[5].eligible || r[5].bindingID != "third" || r[5].index != 2 || r[5].sourcePath != "/state/rules/2" {
		t.Fatal("the display union changed source-local identities or indices")
	}
	display := c.state.(storyObject)["rules"].([]any)
	field := c.owner("/state/rules/6")
	if len(display) != 8 || display[4] != nil || field.bindingID != "third" || field.sourcePath != r[5].sourcePath {
		t.Fatal("the display union lost a malformed slot", field)
	}
	display[3].(storyObject)["do"].([]any)[0].(storyObject)["text"] = "display"
	if r[3].actions[0].(storyObject)["text"] != "original" {
		t.Fatal("display data was used as the runnable rule")
	}
}

func TestPackStateSchemaRuleBudget(t *testing.T) {
	rule := storyFixture(t, `{"id":"same","when":true,"do":[]}`)
	rows := make([]any, 257)
	rows[0], rows[256] = rule, rule
	state := storyObject{"schema": storyObject{"type": "object"}, "rules": rows}
	tail := packDefinitionSource{"tail", storyFixture(t, `{"dshgo":{"state":{"rules":[
		{"id":"same","when":true,"do":[]},{"id":"skipped","when":true,"do":[null]}]}}}`)}
	limit := packStateIssue{"rules_composition_limit", "tail", "/state/rules"}
	c := composePackState(storyObject{"state": state}, []packDefinitionSource{tail})
	if !c.eligible || !c.executable || len(c.rules) != 0 || len(c.issues) != 258 ||
		c.issues[0] != (packStateIssue{"rules_limit", "", "/state/rules"}) ||
		c.issues[1] != (packStateIssue{"rule_duplicate_id", "", "/state/rules/0"}) || c.issues[257] != limit {
		t.Fatal("a duplicate outside the compiled prefix must disable the first rule and all declarations consume slots")
	}
	state["rules"] = rows[:255]
	c = composePackState(storyObject{"state": state}, []packDefinitionSource{tail})
	if len(c.rules) != 2 || c.rules[1].bindingID != "tail" || len(c.issues) != 255 || c.issues[254] != limit {
		t.Fatal("compiled beyond the shared prefix or counted a duplicate across sources")
	}
}

func TestPackStateSchemaRuleCarrier(t *testing.T) {
	pack := packDefinitionSource{"only", storyFixture(t, `{"schemaPatches":[{"path":"","node":{"type":"object"}}],
		"dshgo":{"state":{"rules":null,"future":{"secret":true}}}}`)}
	c := composePackState(nil, []packDefinitionSource{pack})
	if !c.present || !c.executable || !c.eligible || !slices.Equal(c.issues, []packStateIssue{
		{"state_unknown", "only", "/state/future"}, {"rules_shape", "only", "/state/rules"},
	}) {
		t.Fatal(c.issues)
	}
	if rules, ok := c.state.(storyObject)["rules"]; !ok || rules != nil {
		t.Fatal("a single malformed rule declaration must remain unchanged")
	}
	bad := packDefinitionSource{"other", storyFixture(t, `{"dshgo":{"state":{"rules":"invalid"}}}`)}
	c = composePackState(nil, []packDefinitionSource{pack, bad})
	if !stateEqual(c.state.(storyObject)["rules"], []any{}) || len(c.issues) != 3 ||
		c.issues[2] != (packStateIssue{"rules_shape", "other", "/state/rules"}) {
		t.Fatal("display flattening erased a rule diagnostic", c.issues)
	}
	c = composePackState(nil, []packDefinitionSource{bad})
	if !c.present || c.executable || c.root != nil || len(c.issues)+len(c.rules) != 0 {
		t.Fatal("compiled rules without a schema", c.issues)
	}
}
