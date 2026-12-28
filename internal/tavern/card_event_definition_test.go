package tavern

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

// Fingerprints from CardEventDefinition.parse in the Dart engine. The
// supplementary key precedes the BMP private-use key in UTF-16 order.
func TestCardEventDefinitionNative(t *testing.T) {
	raw := storyJSON([]byte(`{
  "v":1,"rules":[
    {"id":"first","name":" 航线 ","when":{"if":[false,{"/":[1,0]},true]},"once":true,
     "expect":[{"path":"/a~1b/~01","exists":true,"value":null},{"path":"","exists":false}],
     "do":[{"type":"notice","text":"今天\n🌊"},{"type":"state","ops":[{"op":"add","path":"/n","value":1}]},
           {"type":"event","name":"arrive","data":{"n":9007199254740993}},
           {"type":"prompt","text":"{{literal}}"},{"type":"unlock","kind":"ending","id":"dock","title":"到港"}],
     "x~/":true},
    {"id":"last","name":" 航线 ","when":null,"do":[]}
  ],
  "tag~/":{"\ue000":[false,-0.0,1.0,1.25,0.0000001,1e21,9007199254740992.0],"🌊":"<>&\u2028\\u2028"}
}`)).(storyObject)
	d := parseEventDefinition(raw, 1)
	if !d.defined || !d.executable || len(d.handlers) != 2 ||
		d.fingerprint != "258a3830a80752cf1cc8d43ea73f8c73fefcd7c010fd393f1f5455b916c1a7b5" {
		t.Fatal("Dart event definition mismatch", d.fingerprint, d.issues)
	}
	if len(d.issues) != 2 || d.issues[0].(storyObject)["kind"] != "unknown" ||
		d.issues[0].(storyObject)["path"] != "/rules/0/x~0~1" || d.issues[1].(storyObject)["path"] != "/tag~0~1" {
		t.Fatal("missing escaped metadata diagnostics", d.issues)
	}
	first, last := d.handlers[0], d.handlers[1]
	if first.id != "first" || last.id != "last" || first.index != 0 || last.index != 1 || first.name != " 航线 " || first.name != last.name ||
		!first.once || last.once || last.when != nil || len(first.actions) != 5 {
		t.Fatal("declaration order, literal name or condition changed")
	}
	if len(first.expect) != 2 || !first.expect[0].exists || first.expect[0].value != nil ||
		!slices.Equal(first.expect[0].path, []string{"a/b", "~1"}) || first.expect[1].exists || len(first.expect[1].path) != 0 {
		t.Fatal("expect did not distinguish a literal null from missing, or decoded a pointer twice")
	}
	row := raw["rules"].([]any)[0].(storyObject)
	row["when"].(storyObject)["if"] = nil
	row["do"].([]any)[3].(storyObject)["text"] = ""
	if first.when.(storyObject)["if"] == nil || first.actions[3].(storyObject)["text"] != "{{literal}}" ||
		first.actions[2].(storyObject)["data"].(storyObject)["n"] != json.Number("9007199254740993") {
		t.Fatal("source edits or numeric conversion changed a compiled handler")
	}
}

func TestCardEventDefinitionIdentity(t *testing.T) {
	missing := parseEventDefinition(nil, 1)
	if missing.defined || missing.executable || len(missing.issues) != 0 ||
		missing.fingerprint != "e5e4708359efaf0fbcd894451102d6426fd9309aa0f7babcf81036e54bb50d77" {
		t.Fatal("unexpected missing registry", missing)
	}
	raw := storyObject{"v": 1, "rules": []any{}}
	if d := parseEventDefinition(raw, 1.0); !d.defined || !d.executable || len(d.handlers) != 0 ||
		d.fingerprint != "305ced34d660db7c5965980284ad728053e754c748644e49dd8ec5333a44943c" {
		t.Fatal("unexpected empty registry", d)
	}
	for _, tc := range []struct {
		value any
		valid bool
		hash  string
	}{
		{storyObject{"nonJsonNumber": "NaN"}, true, "91a1d1c7529faee41027ba8970331c9e0b1845e01b872b04b6657ff3014c6f8b"},
		{math.NaN(), false, "02aa4dde4471e8e6fbb9cdeb3fb4c600ef1c87b6c7c726df472d4a7e0b4fbb49"},
		{json.Number("1e999"), false, "316778e720fbe69547448ba7cfe555e7b9a3f9044a6b5918b568fe4886638f8c"},
		{math.Inf(-1), false, "4a9dab534703d17a38a3d0b07032c6e98cebfd216ae633e03f0d1162ac861eb0"},
	} {
		raw["annotation"] = tc.value
		d := parseEventDefinition(raw, 1)
		if d.executable != tc.valid || d.fingerprint != tc.hash {
			t.Fatal("typed identity differs from Dart", d.fingerprint)
		}
	}
}

func TestCardEventDefinitionLimits(t *testing.T) {
	reject := func(raw, version any, code, path string) {
		t.Helper()
		d := parseEventDefinition(raw, version)
		if !d.defined || d.executable || len(d.handlers) != 0 || len(d.issues) != 1 ||
			d.issues[0].(storyObject)["code"] != code || d.issues[0].(storyObject)["path"] != path {
			t.Fatal("wrong registry rejection", code, d.issues)
		}
	}
	raw := storyObject{"v": 1, "rules": []any{}, "note": ""}
	for _, v := range []any{nil, false, "1", 2} {
		reject(raw, v, "card_events_version", "")
	}
	reject([]any{}, 1, "card_events_shape", "")
	reject(storyObject{"v": 2}, 1, "card_events_version", "/v")
	reject(storyObject{"v": 1, "rules": nil}, 1, "card_events_rules", "/rules")
	doc, _ := directJSON(raw)
	raw["note"] = strings.Repeat("x", (1<<20)-len(doc))
	if !parseEventDefinition(raw, 1).executable {
		t.Fatal("rejected exact 1 MiB UTF-8 registry")
	}
	raw["note"] = raw["note"].(string) + "界"
	reject(raw, 1, "card_events_size", "")
	// Dart jsonEncode uses 73 bytes before padding: 1e5 becomes 100000.0,
	// while -0 and -0.0 re-encode as 0 and -0.0 respectively.
	raw = storyJSON([]byte(`{"v":1,"rules":[],"note":"","n":[1e5,-0.0,-0,1.000,9007199254740992.0]}`)).(storyObject)
	raw["note"] = strings.Repeat("x", (1<<20)-73)
	if d := parseEventDefinition(raw, 1); !d.executable || d.fingerprint != "7e53f605111c9ac677dbf53fbf0838440978f02ed9279374aa59f929a1fb3e4f" {
		t.Fatal("numeric JSON budget or identity differs from Dart")
	}
	raw["note"] = raw["note"].(string) + "x"
	reject(raw, 1, "card_events_size", "")
	rules := make([]any, 257)
	for i := range rules {
		rules[i] = storyObject{"id": fmt.Sprint(i), "name": "signal", "when": true, "do": []any{}}
	}
	raw = storyObject{"v": 1, "rules": rules[:256]}
	if d := parseEventDefinition(raw, 1); len(d.handlers) != 256 {
		t.Fatal("handler limit off by one")
	}
	raw["rules"] = rules
	reject(raw, 1, "card_events_rules_limit", "/rules")
}

func TestCardEventDefinitionInvalidHandlers(t *testing.T) {
	d := parseEventDefinition(storyFixture(t, `{"v":1,"rules":[
		{"id":"dup","name":"signal","when":true,"do":[]},
		{"id":"dup","name":null,"when":true,"do":[]},
		{"id":"missing","name":"signal","do":[]},
		{"id":"once","name":"signal","once":null,"when":true,"do":[]},
		{"id":"hidden","name":"signal","when":{"if":[true,true,{"invalid":1}]},"do":[]},
		{"id":"expect","name":"signal","when":true,"expect":null,"do":[]},
		{"id":"missing-value","name":"signal","when":true,"expect":[{"path":"/n","exists":true}],"do":[]},
		{"id":"extra-value","name":"signal","when":true,"expect":[{"path":"/n","exists":false,"value":null}],"do":[]},
		{"id":"annotation","name":"signal","when":true,"expect":[{"path":"/n","exists":false,"other":0}],"do":[]},
		{"id":"pointer","name":"signal","when":true,"expect":[{"path":"bad","exists":false}],"do":[]},
		{"id":"escape","name":"signal","when":true,"expect":[{"path":"/~2","exists":false}],"do":[]},
		{"id":"action","name":"signal","when":true,"do":[{"type":"notice","text":"x","dynamic":true}]},
		{"id":"good","name":"signal","when":{"/":[1,0]},"do":[{"type":"event","name":"","data":null}]}
	]}`), 1)
	want := []struct{ code, path string }{
		{"card_event_duplicate_id", "/rules/0/id"}, {"card_event_rule", "/rules/1"},
		{"card_event_rule", "/rules/2"}, {"card_event_rule", "/rules/3"},
		{"logic_operator", "/rules/4/when"}, {"card_event_expect", "/rules/5/expect"},
		{"card_event_expect", "/rules/6/expect/0"}, {"card_event_expect", "/rules/7/expect/0"},
		{"card_event_expect", "/rules/8/expect/0"}, {"pointer", ""},
		{"pointer_escape", "/~2"}, {"card_event_action", "/rules/11/do/0"},
	}
	if !d.executable || len(d.handlers) != 1 || d.handlers[0].id != "good" || d.handlers[0].index != 12 || len(d.issues) != len(want) {
		t.Fatal("one invalid declaration affected another handler", d.issues)
	}
	for i, raw := range d.issues {
		issue := raw.(storyObject)
		if issue["kind"] != "invalid" || issue["code"] != want[i].code || issue["path"] != want[i].path {
			t.Fatalf("issue %d: %v", i, issue)
		}
	}
}

func TestCardEventDefinitionLedger(t *testing.T) {
	ledger := storyFixture(t, `{"version":1,"consumed":[{"eventId":"a:b","handlerId":"c"},{"eventId":"a","handlerId":"b:c"}],
		"firedHandlers":["","historical"],"pendingPrompts":[{"id":"old","text":"{{literal}}","metadata":true}]}`)
	if issue := eventRuntimeIssue(ledger); issue != nil {
		t.Fatal("valid historical pairs rejected", issue)
	}
	reject := func(value any, code, path string) {
		t.Helper()
		issue := eventRuntimeIssue(value)
		if issue["code"] != "card_event_runtime_"+code || issue["path"] != "/dshgoDirectorEventRuntime"+path {
			t.Fatal("missing ledger rejection", code, issue)
		}
	}
	reject(nil, "version", "")
	reject(storyObject{"version": 2}, "version", "")
	reject(storyObject{"version": 1, "extra": math.Inf(1)}, "json", "")
	for _, tc := range []struct {
		field, code string
		item        any
	}{
		{"consumed", "consumed", storyObject{"eventId": "a", "handlerId": "b"}},
		{"firedHandlers", "fired", "old"},
		{"pendingPrompts", "pending", storyObject{"id": "old", "text": "literal"}},
	} {
		for _, bad := range []any{nil, []any{true}, []any{tc.item, tc.item}} {
			reject(storyObject{"version": 1, tc.field: bad}, tc.code, "/"+tc.field)
		}
	}
	reject(storyObject{"version": 1, "pendingPrompts": []any{storyObject{"id": "x", "text": 1}}}, "pending", "/pendingPrompts")
}
