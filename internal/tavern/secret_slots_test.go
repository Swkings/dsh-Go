package tavern

import (
	"slices"
	"strings"
	"testing"
)

const secretTestSlot = `{"id":"private-slot","path":"/vault/private~1fact","entityPath":"/entity","unbound":{"exists":true,"value":null},"bindWhen":true,"release":{"id":"private-release","audience":"currentCharacter","when":{"var":"ready"},"template":"private-template {{fact}}"}}`
const secretTestDirector = `{"secretSlots":{"v":1,"slots":[` + secretTestSlot + `]}}`
const secretTestState = `{"schema":{"type":"object","properties":{"vault":{"type":"object","x-dsh-hidden":true,"properties":{"private/fact":{"x-dsh-hidden":false,"type":["string","null"],"x-dsh-by":["rules"]}}},"entity":{"type":"string"},"ready":{"type":"boolean"}}},"init":{"vault":{"private/fact":null},"entity":"private-entity","ready":true}}`
const secretTestCard = `{"name":"Guide","first_mes":"Welcome","extensions":{"dshgo":{"v":1,"state":` + secretTestState + `,"director":` + secretTestDirector + `}}}`

// The declarations mirror t18_secret_slots_test.dart. Compilation is static,
// so the entity and fact do not need to exist in a current chat.
func TestSecretSlots(t *testing.T) {
	const own = `{"v":1,"state":` + secretTestState + `,"director":` + secretTestDirector + `}`
	second := strings.Replace(secretTestSlot, "private-slot", "alternate", 1)
	for _, tc := range []struct{ name, from, to, issue string }{
		{"valid", "", "", ""},
		{"unknown", `"v":1,"slots"`, `"v":1,"private-metadata":true,"slots"`, "secret_unknown"},
		{"enclosing version", `"v":1`, `"v":2`, "secret_version"},
		{"registry version", `"v":1,"slots"`, `"v":2,"slots"`, "secret_version"},
		{"shape", secretTestDirector, `{"secretSlots":[]}`, "secret_shape"},
		{"unknown protection", secretTestDirector, `{"secretSlots":{}}`, "secret_protection_unknown"},
		{"absent schema", secretTestState, "{}", "secret_state_definition"},
		{"second invalid", secretTestSlot, secretTestSlot + ",{}", "secret_slot"},
		{"id", `"private-slot"`, `""`, "secret_slot_string"},
		{"duplicate id", secretTestSlot, secretTestSlot + "," + secretTestSlot, "secret_duplicate_id"},
		{"duplicate path", secretTestSlot, secretTestSlot + "," + second, "secret_duplicate_path"},
		{"pointer", "private~1fact", "private~2fact", "pointer_escape"},
		{"overlap", `"/entity"`, `"/vault"`, "secret_entity_overlap"},
		{"no matching property", "private~1fact", "other", "secret_sink_path"},
		{"array", `"vault":{"type":"object"`, `"vault":{"type":["object","array"]`, "secret_sink_path"},
		{"public", `"x-dsh-hidden":true`, `"x-dsh-hidden":false`, "secret_sink_type"},
		{"parent", `"x-dsh-hidden":true`, `"x-dsh-by":["user"],"x-dsh-hidden":true`, "secret_sink_permission"},
		{"derived", `"x-dsh-hidden":false`, `"x-dsh-derive":"value"`, "secret_sink_permission"},
		{"bad null", `["string","null"]`, `"string"`, "secret_unbound_null"},
		{"extra null", `"exists":true`, `"exists":false`, "secret_unbound"},
		{"wrong audience", "currentCharacter", "anyone", "secret_release"},
		{"invalid operator", `"var":"ready"`, `"private-operator":"ready"`, "logic_operator"},
		{"dynamic", `"bindWhen":true`, `"bindWhen":{"var":{"var":"dynamic"}}`, "logic_dynamic_var"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := strings.Replace(own, tc.from, tc.to, 1)
			var summary secretInspection
			summary.inspectSources(storyJSON([]byte(raw)).(storyObject), nil)
			valid := tc.issue == "" || tc.issue == "secret_unknown"
			if summary.valid != valid || valid && summary.slots != 1 || !valid && summary.slots != 0 || tc.issue != "" && !slices.Contains(summary.issues, tc.issue) {
				t.Fatalf("got valid %t, slots %d, codes %v", summary.valid, summary.slots, summary.issues)
			}
		})
	}
}

func TestSecretSlotLimits(t *testing.T) {
	host := storyObject{"state": storyJSON([]byte(secretTestState))}
	schema := composePackState(host, nil)
	registry := storyObject{"v": 1, "slots": []any{storyJSON([]byte(secretTestSlot))}, "note": ""}
	base, _ := directJSON(registry)
	registry["note"] = strings.Repeat("<", (1<<20)-len(base))
	var s secretInspection
	s.inspect(registry, 1, schema)
	if !s.valid || s.slots != 1 {
		t.Fatal("exact byte limit rejected")
	}
	registry["note"] = registry["note"].(string) + "x"
	s = secretInspection{}
	s.inspect(registry, 1, schema)
	if s.valid || !slices.Contains(s.issues, "secret_size") {
		t.Fatal("size limit ignored")
	}
	s = secretInspection{}
	s.inspect(storyObject{"v": 1, "slots": make([]any, 257)}, 1, schema)
	if s.valid || !slices.Contains(s.issues, "secret_slots_limit") {
		t.Fatal("slot limit ignored")
	}
}
